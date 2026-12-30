package beaconhttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	"github.com/skeletg/skelet/apps/backend/signals/internal/experiment"
	"github.com/skeletg/skelet/apps/backend/signals/internal/lens"
)

const (
	// A full-page DOM snapshot with inlined stylesheets is the large payload - lower drops the snapshot flush, leaving pages with traffic but no heatmap backdrop
	collectBodyMax = 8 << 20
	replayBodyMax  = lens.MaxReplayChunkBytes + 1<<20
	crawlBodyMax   = 8 << 10
	// The tracker flushes on a timer, nowhere near this - without it one 8 MB body fans out into a hundred thousand spine writes
	maxCollectEvents = 2000
)

// Channels answers which channel a beacon belongs to. The suite keeps its own copy of core's active
// set, since every beacon resolves one and neither a call into core nor its tables are within reach
type Channels interface {
	Active(ctx context.Context, id uuid.UUID) bool
	Default(ctx context.Context) (uuid.UUID, bool)
}

// Geo turns a visitor's address into a country for the spine - unset, country attribution is simply absent
type Geo interface {
	Country(ip string) string
}

type (
	Lens interface {
		IngestConfig(ctx context.Context, channelID uuid.UUID) lens.ClientConfig
		Ingest(ctx context.Context, channelID uuid.UUID, anonID string, hit analytics.Hit, b lens.Batch, verifiedCustomer uuid.UUID)
		IngestReplay(ctx context.Context, channelID uuid.UUID, userAgent string, b lens.ReplayBatch, verifiedCustomer uuid.UUID)
	}
	Experiments interface {
		Active(ctx context.Context, channelID uuid.UUID) ([]experiment.Experiment, error)
	}
	Segments interface {
		SlugsForCustomer(ctx context.Context, customerID uuid.UUID) ([]string, error)
	}
	Rollup interface {
		AddBot(channelID uuid.UUID, pageKey, botName, botCat string, at time.Time)
	}
)

type TrackerOptions struct {
	Channels    Channels
	Lens        Lens
	Experiments Experiments
	Segments    Segments
	Geo         Geo
	Rollup      Rollup
	Limiter     Limiter
	// The budget of /t/collect and /t/rec, the two routes that store what they are sent. IngestLimiter counts per address
	// per minute and has no rate of its own; IngestRate is what the store allows, 0 for no limit. Unlike Limiter, which is
	// off until RATE_LIMIT_ENABLED, this one is always counting. With either unset the two routes are not metered
	IngestLimiter RatedLimiter
	IngestRate    func(ctx context.Context) int
	Customers     auth.CustomerVerifier
}

// RatedLimiter is a limiter told its rate on each call - both ratelimit implementations are one
type RatedLimiter interface {
	AllowN(ctx context.Context, key string, rate int) bool
}

type tracker struct{ TrackerOptions }

// Tracker builds the /t handler - channel from X-Channel-Id, and beacons are best-effort: always 204, so a tracking hiccup never surfaces to a shopper
// Every route is per-IP rate-limited: over-limit POSTs drop with the usual 204 and GETs get an honest 429, which both SDKs read as no data
// The two that store what they are sent have a budget that is always on; the other three follow RATE_LIMIT_ENABLED
func Tracker(o TrackerOptions) http.Handler {
	t := tracker{o}
	mux := http.NewServeMux()
	t.route(mux, "GET /t/config", t.switched("config"), t.config)
	t.route(mux, "GET /t/experiments", t.switched("exp"), t.experiments)
	t.route(mux, "POST /t/collect", t.budgeted("collect"), t.collect)
	t.route(mux, "POST /t/rec", t.budgeted("rec"), t.rec)
	t.route(mux, "POST /t/crawl", t.switched("crawl"), t.crawl)
	return mux
}

func (t tracker) switched(limitKey string) func(*http.Request) bool {
	return func(r *http.Request) bool { return allow(t.Limiter, r, "ingest:"+limitKey) }
}

func (t tracker) budgeted(limitKey string) func(*http.Request) bool {
	return func(r *http.Request) bool {
		if t.IngestLimiter == nil || t.IngestRate == nil {
			return true
		}
		return t.IngestLimiter.AllowN(r.Context(), "ingest:"+limitKey+":"+auth.ClientIP(r), t.IngestRate(r.Context()))
	}
}

func (t tracker) route(mux *http.ServeMux, pattern string, admit func(*http.Request) bool, h func(http.ResponseWriter, *http.Request, uuid.UUID)) {
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		channelID, ok := t.channel(r)
		if !ok {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if !admit(r) {
			if r.Method == http.MethodGet {
				httpx.TooManyRequests(w, r)
			} else {
				w.WriteHeader(http.StatusNoContent)
			}
			return
		}
		h(w, r, channelID)
	})
}

// The channel a beacon names - a header-less caller gets the default store, and an id naming no active channel resolves to
// nothing rather than falling back, since serving it would write spine rows nothing can scope
func (t tracker) channel(r *http.Request) (uuid.UUID, bool) {
	ctx := r.Context()
	if raw := strings.TrimSpace(r.Header.Get("X-Channel-Id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil || !t.Channels.Active(ctx, id) {
			return uuid.Nil, false
		}
		return id, true
	}
	return t.Channels.Default(ctx)
}

func (t tracker) config(w http.ResponseWriter, r *http.Request, channelID uuid.UUID) {
	w.Header().Set("Vary", "X-Channel-Id")
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.WriteJSON(w, r, http.StatusOK, t.Lens.IngestConfig(r.Context(), channelID))
}

type expVariation struct {
	Key    string `json:"key"`
	Weight int    `json:"weight"`
	Value  string `json:"value"`
}

type expOut struct {
	Key        string         `json:"key"`
	Coverage   int            `json:"coverage"`
	GoalEvent  string         `json:"goalEvent"`
	Variations []expVariation `json:"variations"`
}

// Active experiments for the storefront SDK - it assigns the visitor from key+weights+coverage and renders the variation value
// Segment-targeted ones are filtered to the SESSION-VERIFIED customer's segments; a client-claimed id could pull any customer's variations
func (t tracker) experiments(w http.ResponseWriter, r *http.Request, channelID uuid.UUID) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Vary", "Authorization, Cookie, X-Channel-Id")
	var custSegments map[string]bool
	if custID := auth.VerifiedStorefrontCustomer(r, t.Customers, channelID); custID != uuid.Nil {
		if slugs, err := t.Segments.SlugsForCustomer(r.Context(), custID); err == nil {
			custSegments = make(map[string]bool, len(slugs))
			for _, s := range slugs {
				custSegments[s] = true
			}
		}
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=60")
	}
	exps, err := t.Experiments.Active(r.Context(), channelID)
	if err != nil {
		slog.ErrorContext(r.Context(), "beacon: experiments not loaded, answering none", "channel_id", channelID, "err", err)
		w.Header().Set("Cache-Control", "no-store") // a blip must not stick at the CDN as "no experiments"
	}
	out := make([]expOut, 0, len(exps))
	for _, e := range exps {
		if e.SegmentSlug != "" && !custSegments[e.SegmentSlug] {
			continue
		}
		vs := make([]expVariation, 0, len(e.Variations))
		for _, v := range e.Variations {
			vs = append(vs, expVariation{Key: v.Key, Weight: v.Weight, Value: v.Value})
		}
		out = append(out, expOut{Key: e.Key, Coverage: e.Coverage, GoalEvent: e.GoalEvent, Variations: vs})
	}
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

func (t tracker) collect(w http.ResponseWriter, r *http.Request, channelID uuid.UUID) {
	defer w.WriteHeader(http.StatusNoContent)
	b, err := decodeBatch(http.MaxBytesReader(w, r.Body, collectBodyMax), maxCollectEvents)
	if err != nil {
		return
	}
	b.AnonID = auth.SanitizeAnonID(b.AnonID) // body ids are client-supplied - garbage becomes anonymous, not a spine row
	// sinceSend is meaningless for web hits - a long span keeps the "<3s = prefetch" rule from firing, machine reflects UA markers
	enr := analytics.Classify(r.UserAgent(), time.Hour)
	// ClientIP honors the trusted-proxy X-Forwarded-For chain, so the spine records the visitor, not the proxy
	hit := analytics.Hit{UA: r.UserAgent(), IP: auth.ClientIP(r), At: time.Now(), Machine: enr.Machine, Device: enr.Device, Client: enr.Client, OS: enr.OS}
	hit.Country = t.Geo.Country(hit.IP)
	// A bot that renders JS fires the tracker too - name it so human Lens metrics can exclude it (/t/crawl is the authoritative crawl record)
	if bot := analytics.DetectBot(r.UserAgent()); bot.IsBot {
		hit.IsBot, hit.BotName, hit.BotCat = true, bot.Name, bot.Category
	}
	// Identity stitching trusts ONLY the session-verified customer - the batch body's customerId is attacker-controlled here
	t.Lens.Ingest(r.Context(), channelID, b.AnonID, hit, b, auth.VerifiedStorefrontCustomer(r, t.Customers, channelID))
}

// Reads a batch one event at a time and stops at the cap, leaving the rest of the body unread. Decoding the whole body first
// and cutting it afterwards let an empty event - three bytes on the wire, a couple of hundred in memory - turn one anonymous
// 8 MB request into gigabytes of allocation. A body that doesn't parse before the cap is refused whole, as it always was
// Keys match the way encoding/json matches them, whatever their case, and one the batch doesn't have is skipped
func decodeBatch(body io.Reader, maxEvents int) (lens.Batch, error) {
	var b lens.Batch
	dec := json.NewDecoder(body)
	opening, err := dec.Token()
	if err != nil {
		return b, err
	}
	if opening == nil {
		return b, nil // a JSON null is an empty batch to Decode, and stays one here
	}
	if d, ok := opening.(json.Delim); !ok || d != '{' {
		return b, errNotABatch
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return b, err
		}
		key, _ := keyTok.(string)
		switch {
		case strings.EqualFold(key, "anonId"):
			if err := dec.Decode(&b.AnonID); err != nil {
				return b, err
			}
		case strings.EqualFold(key, "events"):
			list, err := dec.Token()
			if err != nil {
				return b, err
			}
			if list == nil {
				continue
			}
			if d, ok := list.(json.Delim); !ok || d != '[' {
				return b, errNotABatch
			}
			for dec.More() {
				if len(b.Events) == maxEvents {
					return b, nil
				}
				var e lens.Event
				if err := dec.Decode(&e); err != nil {
					return b, err
				}
				b.Events = append(b.Events, e)
			}
			if _, err := dec.Token(); err != nil {
				return b, err
			}
		default:
			var skipped json.RawMessage
			if err := dec.Decode(&skipped); err != nil {
				return b, err
			}
		}
	}
	_, err = dec.Token()
	return b, err
}

var errNotABatch = errors.New("not a collect batch")

// Session-replay flush (rrweb stream), capped just above the service's chunk guard
func (t tracker) rec(w http.ResponseWriter, r *http.Request, channelID uuid.UUID) {
	defer w.WriteHeader(http.StatusNoContent)
	var rb lens.ReplayBatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, replayBodyMax)).Decode(&rb); err != nil {
		return
	}
	rb.AnonID = auth.SanitizeAnonID(rb.AnonID) // IngestReplay drops an id-less batch, so a garbage id drops the flush whole
	t.Lens.IngestReplay(r.Context(), channelID, r.UserAgent(), rb, auth.VerifiedStorefrontCustomer(r, t.Customers, channelID))
}

// Server-side crawler beacon from the storefront middleware - catches bots that never run the tracker JS (the middleware
// pre-filters on a broad UA regex, DetectBot is authoritative, and the rollup refuses a page key that isn't a bounded path)
func (t tracker) crawl(w http.ResponseWriter, r *http.Request, channelID uuid.UUID) {
	defer w.WriteHeader(http.StatusNoContent)
	var c struct {
		Path string `json:"path"`
		UA   string `json:"ua"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, crawlBodyMax)).Decode(&c); err != nil {
		return
	}
	if bot := analytics.DetectBot(c.UA); bot.IsBot {
		t.Rollup.AddBot(channelID, c.Path, bot.Name, bot.Category, time.Now())
	}
}
