package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"math"
	"net/url"
	"runtime"
	"slices"
	"sort"
	"sync"
	"time"

	// decodeConfig sniffs headers through image.DecodeConfig, so the formats must be registered in every build
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"

	"golang.org/x/image/webp"
	"golang.org/x/sync/singleflight"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// Image derivatives - fit (resized) and cover (focal-cropped) variants built on first request and cached back under derived/<spec>/<key>, so later hits are a plain storage read
// The decode/resample/encode core is build-selected (render_vips.go behind -tags vips, render_purego.go otherwise) - libvips adds webp output and SIMD speed but costs cgo, so host tooling and untagged CI keep the pure path

// Where the resizer answers. The second is the same handler under /api, the one prefix a dashboard already proxies to core
const (
	TransformRoute      = "/media/t/"
	AdminTransformRoute = "/api/media/t/"
	DerivedRoot         = "derived/"
)

func TransformPath(route, key string, w int) string {
	return (&url.URL{Path: fmt.Sprintf("%sw%d/%s", route, SnapWidth(w), key)}).EscapedPath()
}

// What the pure-Go build can read as well as the vips one, so a copy can be promised without knowing the build
var resizable = []string{"image/jpeg", "image/png", "image/webp"}

func CanResize(mime string) bool { return slices.Contains(resizable, mime) }

// The fixed ladder - requests snap UP to the nearest step so arbitrary ?w= values can't create unbounded cache entries
var AllowedWidths = []int{160, 320, 480, 640, 960, 1280, 1600, 2048}

func SnapWidth(w int) int {
	if w <= 0 {
		return AllowedWidths[0]
	}
	i := sort.SearchInts(AllowedWidths, w)
	if i >= len(AllowedWidths) {
		return AllowedWidths[len(AllowedWidths)-1]
	}
	return AllowedWidths[i]
}

// Uploads reach storage through presigned PUT, so they skip the server's body cap - the source can be any size, and decode allocates roughly w*h*4 bytes regardless of output size
// Without a cap, one 10000x10000 upload across the width ladder can OOM the process
const (
	defaultMaxSourcePixels = 40_000_000 // ~40 MP, i.e. 8000x5000
	defaultRenderWait      = 3 * time.Second
	// Past this an original is refused on its size alone, before a byte of it is read - the store holds videos and PDFs under
	// the same keys the route takes, and a picture anyone would resize is a small fraction of it
	defaultMaxSourceBytes = 32 << 20
)

// The original is over the pixel cap or the byte cap, so there's no derivative - callers 422 rather than retry
var ErrSourceTooLarge = errors.New("media: source image exceeds the size cap")

// The original is in a format this build can't decode (HEIC from an iPhone, say) - not a storage fault, so callers 415 rather than 502 on every request
var ErrUnsupportedSource = errors.New("media: source image format can't be rendered")

// How long one shared render may run - it's detached from the request that started it, so it needs its own bound
const RenderTimeout = 30 * time.Second

// The object storage a Transformer reads originals from and caches derivatives into
type Store interface {
	GetBytes(ctx context.Context, key string) ([]byte, error)
	GetBytesTyped(ctx context.Context, key string) ([]byte, string, error)
	PutBytes(ctx context.Context, key string, data []byte, contentType string) error
	Head(ctx context.Context, key string) (int64, string, bool, error)
	HasPublicBase() bool
	PublicURL(key string) string
}

// Every render slot taken and the wait elapsed - callers 503 with Retry-After
var ErrBusy = errors.New("media: image render capacity saturated")

type Transformer struct {
	storage         Store
	maxSourcePixels int
	maxSourceBytes  int64
	// Originals this store's copy of which can't be resized, each for a minute - see refusals
	refused *refusals
	// Bounds concurrent decode and resample, the only CPU-heavy work here - callers WAIT for a slot and only fail once renderWait elapses, so a burst queues instead of stampeding
	sem        chan struct{}
	renderWait time.Duration
	// Folds concurrent misses on the same derivative into one render - a cache purge or crawler sweep would otherwise resample it per request
	inflight singleflight.Group
}

func NewTransformer(s Store) *Transformer {
	// Half the CPUs - renders share the box with request serving, and CatmullRom eats whatever it's given
	slots := max(runtime.GOMAXPROCS(0)/2, 1)
	return &Transformer{
		storage:         s,
		maxSourcePixels: defaultMaxSourcePixels,
		maxSourceBytes:  defaultMaxSourceBytes,
		refused:         newRefusals(),
		sem:             make(chan struct{}, slots),
		renderWait:      defaultRenderWait,
	}
}

func (t *Transformer) SetMaxSourceBytes(n int64) {
	if n > 0 {
		t.maxSourceBytes = n
	}
}

func (t *Transformer) SetMaxSourcePixels(n int) {
	if n > 0 {
		t.maxSourcePixels = n
	}
}

// The same limits and the same render slots over another store, so a second store doesn't double what the box decodes at once
// What was refused is its own: a key names one file in one store
func (t *Transformer) ForStore(s Store) *Transformer {
	return &Transformer{storage: s, maxSourcePixels: t.maxSourcePixels, maxSourceBytes: t.maxSourceBytes, refused: newRefusals(), sem: t.sem, renderWait: t.renderWait}
}

// How many decodes run at once and how long a caller queues before ErrBusy - zeros keep the defaults
func (t *Transformer) SetRenderConcurrency(slots int, wait time.Duration) {
	if slots > 0 {
		t.sem = make(chan struct{}, slots)
	}
	if wait > 0 {
		t.renderWait = wait
	}
}

// The object key a (spec, original) pair caches under - exported so a caller can build a warm derivative's public URL without a render
// webp derivatives live in their own keyspace so a jpeg cached before the vips rollout can't mask the upgrade, and both formats can coexist for Accept-negotiated serving
func DerivedKey(key string, w, h int, webp bool) string {
	spec := fmt.Sprintf("w%d", w)
	if h > 0 {
		spec = fmt.Sprintf("w%dh%d", w, h)
	}
	if webp {
		spec += "-webp"
	}
	return DerivedRoot + spec + "/" + key
}

func SnapSpec(w, h int) (int, int) {
	w = SnapWidth(w)
	if h > 0 {
		h = SnapWidth(h)
	}
	return w, h
}

// A ready derivative's public URL, so a caller can redirect instead of proxying bytes - empty with no public base, since the internal endpoint isn't browser-reachable, or when the derivative isn't built yet
func (t *Transformer) WarmURL(ctx context.Context, key string, w, h int, webp bool) string {
	if !t.storage.HasPublicBase() {
		return ""
	}
	w, h = SnapSpec(w, h)
	dkey := DerivedKey(key, w, h, webp && CanEncodeWebP)
	if _, _, ok, _ := t.storage.Head(ctx, dkey); !ok { //nolint:errcheck // a store that cannot answer reads as no copy yet, and the transform route renders one
		return ""
	}
	return t.storage.PublicURL(dkey)
}

func (t *Transformer) acquire(ctx context.Context) error {
	timer := time.NewTimer(t.renderWait)
	defer timer.Stop()
	select {
	case t.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ErrBusy
	}
}

func (t *Transformer) release() { <-t.sem }

// Derivative bytes and content type for an original key - w snaps to the ladder, h is optional, and when set the output is a w x h cover-crop around the focal point, where 0.5,0.5 is centre - Never upscales
// webp asks for webp output - honored only in vips builds, so a pure build quietly serves the jpeg/png variant instead
func (t *Transformer) Transform(ctx context.Context, key string, w, h int, focalX, focalY float64, webp bool) ([]byte, string, error) {
	// Before the store is asked anything: an original that was just refused is refused again at no cost
	if err := t.refused.of(key); err != nil {
		return nil, "", err
	}
	webp = webp && CanEncodeWebP
	w, h = SnapSpec(w, h)
	dkey := DerivedKey(key, w, h, webp)
	if data, ctype, ok := t.cached(ctx, dkey); ok {
		return data, ctype, nil
	}

	// One render per derivative no matter how many raced in, and waiters share its result - it runs detached from whichever request started it, so that shopper closing the tab no longer failed every request queued behind it, and each caller still gives up on its own context
	type rendered struct {
		data  []byte
		ctype string
	}
	ch := t.inflight.DoChan(dkey, func() (any, error) {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), RenderTimeout)
		defer cancel()
		if data, ctype, ok := t.cached(rctx, dkey); ok {
			return rendered{data, ctype}, nil
		}
		if err := t.acquire(rctx); err != nil {
			return nil, err
		}
		defer t.release()
		data, ctype, err := t.render(rctx, key, dkey, w, h, focalX, focalY, webp)
		if err != nil {
			return nil, err
		}
		return rendered{data, ctype}, nil
	})
	select {
	case res := <-ch:
		if res.Err != nil {
			return nil, "", res.Err
		}
		out := res.Val.(rendered)
		return out.data, out.ctype, nil
	case <-ctx.Done():
		return nil, "", ctx.Err()
	}
}

// A ready derivative in one round trip - any read failure is a miss, and the render path regenerates it
func (t *Transformer) cached(ctx context.Context, dkey string) ([]byte, string, bool) {
	data, ctype, err := t.storage.GetBytesTyped(ctx, dkey)
	if err != nil {
		return nil, "", false
	}
	return data, ctype, true
}

// The fetch, decode/resample/encode and cache-back, holding a slot throughout - the pixel work is renderBytes, selected by build tag
// What the original's own bytes rule out is remembered: too large, too many pixels, or nothing this build can draw. A store
// that failed or an original that isn't there is not, since the next request may find otherwise
// Every image request meets a store that cannot be written to, so it is said once a minute
var copyNotStored = applog.NewThrottle(time.Minute, 1)

func (t *Transformer) render(ctx context.Context, key, dkey string, w, h int, focalX, focalY float64, webp bool) ([]byte, string, error) {
	// The size comes from the store's index, so an original that is too large is never read. One the store can't describe goes
	// on to the read, whose error is the one callers already tell apart
	if size, _, exists, err := t.storage.Head(ctx, key); err == nil && exists && size > t.maxSourceBytes {
		return nil, "", t.refused.remember(key, fmt.Errorf("%s: %w: %d bytes, cap %d", key, ErrSourceTooLarge, size, t.maxSourceBytes))
	}
	raw, err := t.storage.GetBytes(ctx, key)
	if err != nil {
		return nil, "", fmt.Errorf("load original: %w", err)
	}
	// Header-only size check - the allocation guard, so it runs before any decode
	if err := checkSourceSize(raw, t.maxSourcePixels); err != nil {
		return nil, "", t.refused.remember(key, fmt.Errorf("%s: %w", key, err))
	}
	data, ctype, err := renderBytes(raw, w, h, focalX, focalY, webp)
	if err != nil {
		return nil, "", t.refused.remember(key, fmt.Errorf("render %s: %w", key, err))
	}
	// Cache-back is best-effort - a write hiccup shouldn't fail the response, and the next request just regenerates
	if perr := t.storage.PutBytes(ctx, dkey, data, ctype); perr != nil && copyNotStored.First("") {
		slog.WarnContext(ctx, "resized copy not stored, every request renders it again", "key", dkey, "err", perr)
	}
	return data, ctype, nil
}

// How long a refusal stands, and how many are held - a minute is long enough to stop a refused original being fetched again
// on every request for it, and short enough that a replaced file is noticed
const (
	refusalTTL  = time.Minute
	maxRefusals = 4096
)

// Originals that could not be resized for a reason their own bytes decide, so asking again would only read them again
// Held per process: a second pod learns the same thing on its own first ask
type refusals struct {
	mu  sync.Mutex
	at  map[string]refusal
	now func() time.Time
}

type refusal struct {
	err   error
	until time.Time
}

func newRefusals() *refusals {
	return &refusals{at: map[string]refusal{}, now: time.Now}
}

func (r *refusals) of(key string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	held, ok := r.at[key]
	if !ok {
		return nil
	}
	if !r.now().Before(held.until) {
		delete(r.at, key)
		return nil
	}
	return held.err
}

// Returns the error it was given, so a refusal is recorded where it is returned
func (r *refusals) remember(key string, err error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if _, known := r.at[key]; !known && len(r.at) >= maxRefusals {
		oldest, oldestUntil := "", time.Time{}
		for k, held := range r.at {
			if !now.Before(held.until) {
				delete(r.at, k)
				continue
			}
			if oldest == "" || held.until.Before(oldestUntil) {
				oldest, oldestUntil = k, held.until
			}
		}
		if len(r.at) >= maxRefusals {
			delete(r.at, oldest)
		}
	}
	r.at[key] = refusal{err: err, until: now.Add(refusalTTL)}
	return err
}

// Rejects an original whose pixel count would blow the budget, reading dimensions from the header - wraps ErrSourceTooLarge so callers can 422
func checkSourceSize(raw []byte, maxPixels int) error {
	cfg, _, err := decodeConfig(raw)
	if errors.Is(err, image.ErrFormat) {
		return fmt.Errorf("%w: %w", ErrUnsupportedSource, err)
	}
	if err != nil {
		return fmt.Errorf("decode config: %w", err)
	}
	if px := cfg.Width * cfg.Height; px > maxPixels {
		return fmt.Errorf("%w: %dx%d = %d px, cap %d", ErrSourceTooLarge, cfg.Width, cfg.Height, px, maxPixels)
	}
	return nil
}

// Reads just the header - dimensions without the pixels
func decodeConfig(raw []byte) (image.Config, string, error) {
	if cfg, err := webp.DecodeConfig(bytes.NewReader(raw)); err == nil {
		return cfg, "webp", nil
	}
	return image.DecodeConfig(bytes.NewReader(raw))
}

// coverBox solves the cover-crop target: shrink the w x h box instead of upscaling, then the scale that covers it - shared by both render paths so a build switch can't change geometry
func coverBox(sw, sh, w, h int) (scale float64, outW, outH int) {
	scale = math.Max(float64(w)/float64(sw), float64(h)/float64(sh))
	if scale > 1 {
		ratio := 1 / scale
		w = max(int(math.Round(float64(w)*ratio)), 1)
		h = max(int(math.Round(float64(h)*ratio)), 1)
		scale = math.Max(float64(w)/float64(sw), float64(h)/float64(sh))
	}
	return scale, w, h
}

// cropOrigin centres the outW x outH window on the focal point, clamped inside the scaled aw x ah image - 0,0 focal means centre
func cropOrigin(aw, ah, outW, outH int, focalX, focalY float64) (x, y int) {
	if focalX <= 0 && focalY <= 0 {
		focalX, focalY = 0.5, 0.5
	}
	focalX = math.Min(1, math.Max(0, focalX))
	focalY = math.Min(1, math.Max(0, focalY))
	x = int(math.Round(focalX*float64(aw))) - outW/2
	y = int(math.Round(focalY*float64(ah))) - outH/2
	return clampInt(x, 0, aw-outW), clampInt(y, 0, ah-outH)
}

func clampInt(v, lo, hi int) int {
	if hi < lo {
		hi = lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
