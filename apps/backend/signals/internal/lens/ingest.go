package lens

import (
	"context"
	"maps"
	"time"
	"unicode/utf16"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/signals/internal/aiactivity"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	signalsdb "github.com/skeletg/skelet/apps/backend/signals/internal/db/sqlc"
)

// One behavioural event in an ingest batch, the wire shape the storefront tracker posts to /t - fields are sparse, only those relevant to the event Type are set
type Event struct {
	ID         string         `json:"id"`   // client-generated; idempotency key
	Type       string         `json:"type"` // page_view | custom | click | move | scroll | snapshot
	PageKey    string         `json:"pageKey"`
	Title      string         `json:"title"`
	Referrer   string         `json:"referrer"`
	Viewport   string         `json:"viewport"` // desktop | tablet | mobile
	X          int            `json:"x"`
	Y          int            `json:"y"`
	Depth      int            `json:"depth"`
	Selector   string         `json:"selector"`
	Text       string         `json:"text"`
	State      string         `json:"state"` // UI state key (default | sidebar/modal name); empty → "default"
	LayoutHash string         `json:"layoutHash"`
	HTML       string         `json:"html"` // rrweb-serialized DOM as JSON (snapshot)
	Width      int            `json:"width"`
	Height     int            `json:"height"`
	TS         int64          `json:"ts"`   // epoch ms (optional)
	Name       string         `json:"name"` // custom event name
	Props      map[string]any `json:"props"`
}

type Batch struct {
	AnonID string  `json:"anonId"`
	Events []Event `json:"events"`
}

// The events binned into the heatmap grid
var heatmapEvents = map[string]bool{"click": true, "move": true, "scroll": true}

type cellKey struct {
	page, viewport, state, kind string
	x, y                        int
}
type elemKey struct {
	page, viewport, selector string
}

// Routes a batch onto the spine and the aggregate tables, best-effort so one bad event never drops the rest page_view and custom land on the spine; click, move and scroll bin into the grid, pre-aggregated here so the upsert loop is bounded by distinct cells rather than raw points; snapshots upsert once per layout verifiedCustomer is the customer proven by the request's session token, and the identify path stitches ONLY to it - the batch body's customerId is client-supplied and forgeable, and trusting it let any request bind any anon id to any customer, poisoning that profile and triggering attacker-chosen marketing email through the browse-abandonment scanner
func (s *Service) Ingest(ctx context.Context, channelID uuid.UUID, anonID string, hit analytics.Hit, b Batch, verifiedCustomer uuid.UUID) {
	// The tracker is told these settings and honours them; anything else that posts here isn't, and switching Lens off has to mean
	// nothing more is stored. The sample is the tracker's own - the same bucket of the same id - so the two never disagree on a visitor
	if cfg := s.IngestConfig(ctx, channelID); !cfg.Enabled || !sampledIn(anonID, cfg.SamplingRate) {
		return
	}
	kept := b.Events[:0]
	for i := range b.Events {
		if hit.IsBot && heatmapEvents[b.Events[i].Type] {
			continue // a crawler's clicks and scrolls would skew the heatmaps, which have no bot filter
		}
		if clean(&b.Events[i]) {
			kept = append(kept, b.Events[i])
		}
	}
	b.Events = kept
	captureMoves := s.captureMoves(ctx, channelID)
	cells := map[cellKey]int64{}
	elems := map[elemKey]struct {
		text string
		n    int64
	}{}

	for _, e := range b.Events {
		state := stateOr(e.State)
		switch e.Type {
		case analytics.EventPageView:
			if s.planned(channelID, e.Type, e) {
				s.recordView(ctx, channelID, anonID, hit, e)
			}
		case analytics.EventCustom:
			if s.planned(channelID, e.Name, e) {
				s.recordCustom(ctx, channelID, anonID, hit, e)
			}
		case analytics.EventIdentify:
			// Stitch only to the session-verified customer - no token, no stitch
			if verifiedCustomer != uuid.Nil && anonID != "" {
				applog.Survived(ctx, s.rec.Identify(ctx, anonID, verifiedCustomer, channelID), "lens: visitor not stitched to the customer", "anon_id", anonID, "customer_id", verifiedCustomer)
			}
		case "click":
			// Binned per the click's UI state, resolved on the client at click time, so overlay clicks land on the open-state snapshot and default clicks on the default one
			cells[cellKey{e.PageKey, e.Viewport, state, "click", e.X / cellSize, e.Y / cellSize}]++
			if e.Selector != "" {
				k := elemKey{e.PageKey, e.Viewport, e.Selector}
				v := elems[k]
				v.n++
				v.text = e.Text
				elems[k] = v
			}
		case "move":
			if captureMoves {
				cells[cellKey{e.PageKey, e.Viewport, state, "move", e.X / cellSize, e.Y / cellSize}]++
			}
		case "scroll":
			cells[cellKey{e.PageKey, e.Viewport, state, "scroll", 0, clampDepth(e.Depth)}]++
		case "snapshot":
			s.storeSnapshot(ctx, channelID, state, e)
		}
	}

	// The grid goes to the spine as raw increments - a viral page would turn per-cell upserts into hot-row lock contention
	// Key and timestamp both come from the first event, so a sendBeacon retransmit reproduces the flush byte-for-byte and collapses on the same dedupe key
	batchKey, at := anonID, time.Time{}
	for _, e := range b.Events {
		if e.ID != "" {
			batchKey, at = e.ID, msToTime(e.TS)
			break
		}
	}
	cellsInc := make([]analytics.LensCellIncrement, 0, len(cells))
	for k, n := range cells {
		cellsInc = append(cellsInc, analytics.LensCellIncrement{PageKey: k.page, Viewport: k.viewport, State: k.state, Kind: k.kind, X: k.x, Y: k.y, N: n})
	}
	elemsInc := make([]analytics.LensElementIncrement, 0, len(elems))
	for k, v := range elems {
		elemsInc = append(elemsInc, analytics.LensElementIncrement{PageKey: k.page, Viewport: k.viewport, Selector: k.selector, Text: v.text, N: v.n})
	}
	applog.Survived(ctx, s.rec.RecordLensGrid(ctx, channelID, batchKey, at, cellsInc, elemsInc), "lens: heatmap clicks of a batch not recorded", "channel_id", channelID, "cells", len(cellsInc), "elements", len(elemsInc))
}

// The row goes first and the upload only follows a new one, so a later post for a known layout can't replace its backdrop
func (s *Service) storeSnapshot(ctx context.Context, channelID uuid.UUID, state string, e Event) {
	if e.HTML == "" || e.LayoutHash == "" || s.blobs == nil {
		return
	}
	if !s.snapshotPageAllowed(ctx, channelID, e.PageKey, state) {
		return
	}
	key := snapshotBlobKey(channelID, e.PageKey, e.Viewport, state, e.LayoutHash)
	n, err := s.q.LensInsertSnapshot(ctx, signalsdb.LensInsertSnapshotParams{
		ChannelID: channelID, PageKey: e.PageKey, ViewportBucket: e.Viewport, StateKey: state,
		LayoutHash: e.LayoutHash, BlobKey: key, Width: int32(e.Width), Height: int32(e.Height), MaxLayouts: maxSnapshotLayouts,
	})
	if err != nil {
		applog.Survived(ctx, err, "lens: page snapshot not kept, its row could not be written", "channel_id", channelID, "page_key", e.PageKey)
		return
	}
	pk := signalsdb.LensTouchSnapshotParams{ChannelID: channelID, PageKey: e.PageKey, ViewportBucket: e.Viewport, StateKey: state, LayoutHash: e.LayoutHash}
	if n == 0 {
		applog.Survived(ctx, s.q.LensTouchSnapshot(ctx, pk), "lens: page snapshot not marked as seen again", "channel_id", channelID, "page_key", e.PageKey)
		return
	}
	if err := s.blobs.PutBytes(ctx, key, gzipBytes([]byte(e.HTML)), "application/octet-stream"); err != nil {
		applog.Survived(ctx, err, "lens: page snapshot not stored, its row is taken back", "channel_id", channelID, "page_key", e.PageKey, "key", key)
		applog.Survived(ctx, s.q.LensDeleteSnapshot(ctx, signalsdb.LensDeleteSnapshotParams(pk)), "lens: row of a page snapshot that was not stored not deleted", "channel_id", channelID, "page_key", e.PageKey)
	}
}

const pagesFullFor = 30 * time.Second

type pagesFullMemo struct {
	limit int64
	until time.Time
}

// Page keys and states are the sender's own strings, so the layouts-per-page cap alone bounds nothing. A channel keeps
// backdrops for a number of pages - a page in each state counting as one - and past it only the pages it already has are
// stored. The count runs for a page the channel does not have, and once it finds the channel full that is remembered for
// a while, so a flood of invented pages costs a lookup each
func (s *Service) snapshotPageAllowed(ctx context.Context, channelID uuid.UUID, pageKey, state string) bool {
	limit := s.snapshotMaxPages(ctx, channelID)
	if limit <= 0 {
		return true
	}
	known, err := s.q.LensSnapshotPageKnown(ctx, signalsdb.LensSnapshotPageKnownParams{ChannelID: channelID, PageKey: pageKey, StateKey: state})
	if err != nil {
		return false
	}
	if known {
		return true
	}
	if v, ok := s.pagesFull.Load(channelID); ok {
		if m, ok := v.(pagesFullMemo); ok && m.limit == limit && time.Now().Before(m.until) {
			return false
		}
	}
	pages, err := s.q.LensSnapshotPageCount(ctx, channelID)
	if err != nil {
		return false
	}
	if pages >= limit {
		s.pagesFull.Store(channelID, pagesFullMemo{limit: limit, until: time.Now().Add(pagesFullFor)})
		return false
	}
	return true
}

func (s *Service) snapshotMaxPages(ctx context.Context, channelID uuid.UUID) int64 {
	if s.cfg != nil {
		if v, err := s.cfg.Int(ctx, cfgSnapshotMaxPages, &channelID); err == nil && v >= 0 {
			return v
		}
	}
	return DefaultSnapshotMaxPages
}

func stateOr(s string) string {
	if s == "" {
		return "default"
	}
	return s
}

// The cursor-move firehose kill-switch, defaulting true and defended server-side even though the client honors it too
func (s *Service) captureMoves(ctx context.Context, channelID uuid.UUID) bool {
	if s.cfg == nil {
		return true
	}
	if v, err := s.cfg.Bool(ctx, cfgCaptureMoves, &channelID); err == nil {
		return v
	}
	return true
}

func clampDepth(d int) int {
	if d < 0 {
		return 0
	}
	if d > 100 {
		return 100
	}
	return d
}

func (s *Service) recordView(ctx context.Context, channelID uuid.UUID, anonID string, hit analytics.Hit, e Event) {
	props := map[string]any{}
	// Structured page context the page annotated itself with (entity, entity_name, entity_image, entity_price, sku), powering rich timeline rows - merged first so the server-authoritative keys below always win
	maps.Copy(props, e.Props)
	props["page_key"] = e.PageKey
	props["viewport"] = e.Viewport
	if e.Title != "" {
		props["title"] = e.Title
	}
	if e.Referrer != "" {
		props["referrer"] = e.Referrer
	}
	if hit.Device != "" {
		props["device"] = hit.Device
	}
	if hit.Client != "" {
		props["client"] = hit.Client
	}
	if hit.OS != "" {
		props["os"] = hit.OS
	}
	if hit.Country != "" {
		props["country"] = hit.Country
	}
	// Truncated before storage, data minimisation on the long-retention spine - geo enrichment already ran on the full address
	if ip := analytics.AnonymizeIP(hit.IP); ip != "" {
		props["ip"] = ip
	}
	// Comprehensive crawl analytics come from the server-side beacon, this only keeps human Lens metrics honest
	if hit.IsBot {
		hit.FlagBot(props)
	} else if s.rollup != nil {
		// Feeds the bot dashboard's bot-vs-human counter, the Lens-hub view breakdowns and the visitor seen-table, so the hub reads bounded rollups rather than raw spine events - bots are excluded, their crawls counted via the beacon
		s.rollup.AddHumanView(channelID, e.PageKey, hit.Device, e.Referrer, anonID, hit.At)
		// Product views also feed the browse-abandonment scanner, anon-keyed and resolved to a customer at scan time via the identity table
		if anonID != "" && asString(props["entity"]) == "product" {
			s.rollup.AddBrowse(channelID, anonID, e.PageKey, asString(props["sku"]), asString(props["entity_name"]), asString(props["entity_image"]), hit.At)
		}
	}
	_, err := s.rec.RecordWeb(ctx, analytics.WebSpec{
		EventName: analytics.EventPageView,
		ChannelID: channelID,
		AnonID:    anonID,
		EventID:   orEventID(e.ID),
		At:        msToTime(e.TS),
		Props:     props,
	})
	applog.Survived(ctx, err, "lens: page view not recorded", "channel_id", channelID, "page_key", e.PageKey)
}

// Holds a browser event to the tracking plan, counting what it strips for Data health - false drops the event
func (s *Service) planned(channelID uuid.UUID, name string, e Event) bool {
	keep, issues := analytics.ApplyPlan(name, e.Props)
	if s.rollup != nil {
		for _, is := range issues {
			s.rollup.AddSignal(channelID, is.Kind, is.Key(), msToTime(e.TS))
		}
	}
	return keep
}

func (s *Service) recordCustom(ctx context.Context, channelID uuid.UUID, anonID string, hit analytics.Hit, e Event) {
	props := map[string]any{"name": e.Name, "page_key": e.PageKey}
	maps.Copy(props, e.Props)
	name := customName(e.Name)
	// A bot's interactions stay out of the human rollups, and a promoted event has its own spine name instead of a rollup
	if hit.IsBot {
		hit.FlagBot(props)
	} else if name == analytics.EventCustom {
		switch e.Name {
		case analytics.EventRageClick, analytics.EventDeadClick, analytics.EventJSError, analytics.EventWebVitals:
			// Reserved UX signals roll into their own dim and bump the recording's counter, but do NOT feed the interactions list - still stored on the spine, whose raw props drive the errors list and vitals percentiles
			s.recordSignal(ctx, channelID, e)
		case analytics.EventSearch:
			// On-site search rolls the normalized term into dim='search', plus a gap dim when it came up short - kept out of the interactions list, with raw props on the spine for a future search-to-conversion funnel
			s.recordSearch(ctx, channelID, e)
		case evOverviewShown, evOverviewClick, evOverviewChat:
			s.recordOverview(channelID, e)
		default:
			if s.rollup != nil {
				// Named UI interactions stay 'custom' and feed the hub's interactions list
				s.rollup.AddInteraction(channelID, e.Name, msToTime(e.TS))
			}
		}
	}
	_, err := s.rec.RecordWeb(ctx, analytics.WebSpec{
		EventName: name,
		ChannelID: channelID,
		AnonID:    anonID,
		EventID:   orEventID(e.ID),
		At:        msToTime(e.TS),
		Props:     props,
	})
	applog.Survived(ctx, err, "lens: event not recorded", "channel_id", channelID, "event", name)
}

// The spine name a custom event is stored under - known browsing events, currently facet selections and the client
// funnel steps, are promoted out of the generic "custom" channel so they're countable and selectable as funnel steps.
// The funnel steps are client-emitted, so consent-gated and sampled - the server's cart and order events stay the source of truth
func customName(name string) string {
	switch name {
	case analytics.EventProductFilter, analytics.EventViewItem, analytics.EventBeginCheckout, analytics.EventPurchase:
		return name
	}
	return analytics.EventCustom
}

// Rolls page-level counts into lens_traffic_daily under the signal's own dim and bumps the recording's per-session counter when the event carries a replay sessionId - web vitals get neither, their percentiles come from raw spine props
func (s *Service) recordSignal(ctx context.Context, channelID uuid.UUID, e Event) {
	var dim, kind string
	switch e.Name {
	case analytics.EventRageClick:
		dim, kind = "rage", "rage"
	case analytics.EventDeadClick:
		dim, kind = "dead", "dead"
	case analytics.EventJSError:
		dim, kind = "error", "error"
	}
	if dim != "" && s.rollup != nil {
		s.rollup.AddSignal(channelID, dim, e.PageKey, msToTime(e.TS))
	}
	if kind != "" {
		if sid, ok := e.Props["sessionId"].(string); ok && sid != "" {
			if su, err := uuid.Parse(sid); err == nil {
				applog.Survived(ctx, s.q.LensBumpSessionSignal(ctx, signalsdb.LensBumpSessionSignalParams{Kind: kind, ID: su, ChannelID: channelID}), "lens: session signal not counted", "session_id", su, "kind", kind)
			}
		}
	}
}

// The search dims - lens.sql spells them out too
const (
	dimSearch        = "search"
	dimSearchZero    = "search_zero"    // the search returned nothing
	dimSearchMeaning = "search_meaning" // only search by meaning found anything
)

// The storefront's AI overview above search results, each keyed by the search it was written for
const (
	evOverviewShown = analytics.EventOverviewShown
	evOverviewClick = analytics.EventOverviewClick
	evOverviewChat  = analytics.EventOverviewChat

	dimOverviewShown = "overview_shown"
	dimOverviewClick = "overview_click"
	dimOverviewChat  = "overview_chat"
)

func (s *Service) recordOverview(channelID uuid.UUID, e Event) {
	term := normalizeQuery(propString(e.Props["query"]))
	if s.rollup == nil || term == "" {
		return
	}
	dim := dimOverviewShown
	switch e.Name {
	case evOverviewClick:
		dim = dimOverviewClick
	case evOverviewChat:
		dim = dimOverviewChat
	}
	s.rollup.AddSignal(channelID, dim, term, msToTime(e.TS))
}

// dim='search' keyed by the normalized term, plus one of the gap dims - both merchandising gaps
func (s *Service) recordSearch(ctx context.Context, channelID uuid.UUID, e Event) {
	if s.rollup == nil {
		return
	}
	term := normalizeQuery(propString(e.Props["query"]))
	if term == "" {
		return
	}
	at := msToTime(e.TS)
	s.rollup.AddSignal(channelID, dimSearch, term, at)
	if resultsZero(e.Props["results"]) {
		s.rollup.AddSignal(channelID, dimSearchZero, term, at)
	} else if e.Props["byMeaningOnly"] == true {
		s.rollup.AddSignal(channelID, dimSearchMeaning, term, at)
	}
}

// Lower-cases, trims, collapses internal whitespace and caps at 80 runes - bounds rollup key cardinality and groups "Red Shoes" with "red  shoes"
func normalizeQuery(q string) string { return aiactivity.NormalizeTerm(q) }

func propString(v any) string {
	s, _ := v.(string)
	return s
}

// A missing or unknown value counts as non-zero, so we never falsely flag a zero-result search
func resultsZero(v any) bool {
	switch n := v.(type) {
	case float64:
		return n == 0
	case int:
		return n == 0
	case int64:
		return n == 0
	default:
		return false
	}
}

// The GET /t/config response - the knobs the storefront tracker honors - Defaults are permissive so a fresh install tracks out of the box
type ClientConfig struct {
	Enabled            bool `json:"enabled"`
	SamplingRate       int  `json:"samplingRate"`
	CaptureMoves       bool `json:"captureMoves"`
	ReplayEnabled      bool `json:"replayEnabled"`
	ReplaySamplingRate int  `json:"replaySamplingRate"` // anonymous-visitor sample %; logged-in always recorded
	ReplayMaxMinutes   int  `json:"replayMaxMinutes"`   // per-session recording cap; 0 = no cap
}

// The visitor's 0-99 bucket as the storefront tracker computes it (sampleBucket in storefront-core's analytics/visitor.ts):
// 32-bit FNV-1a over the id's UTF-16 code units, each folded in whole
func sampleBucket(id string) int {
	h := uint32(2166136261)
	for _, unit := range utf16.Encode([]rune(id)) {
		h ^= uint32(unit)
		h *= 16777619
	}
	return int(h % 100)
}

// Whether a visitor falls inside a sample of rate percent. A visitor with no id is in no sample short of everyone
func sampledIn(id string, rate int) bool {
	switch {
	case rate >= 100:
		return true
	case rate <= 0 || id == "":
		return false
	}
	return sampleBucket(id) < rate
}

func (s *Service) IngestConfig(ctx context.Context, channelID uuid.UUID) ClientConfig {
	cfg := ClientConfig{Enabled: true, SamplingRate: 100, CaptureMoves: true, ReplayEnabled: true, ReplaySamplingRate: 10, ReplayMaxMinutes: defaultReplayMaxMinutes}
	if s.cfg == nil {
		return cfg
	}
	if v, err := s.cfg.Bool(ctx, cfgEnabled, &channelID); err == nil {
		cfg.Enabled = v
	}
	if v, err := s.cfg.Int(ctx, cfgSamplingRate, &channelID); err == nil && v >= 0 {
		cfg.SamplingRate = int(v)
	}
	if v, err := s.cfg.Bool(ctx, cfgCaptureMoves, &channelID); err == nil {
		cfg.CaptureMoves = v
	}
	if v, err := s.cfg.Bool(ctx, cfgReplayEnabled, &channelID); err == nil {
		cfg.ReplayEnabled = v
	}
	if v, err := s.cfg.Int(ctx, cfgReplaySamplingRate, &channelID); err == nil && v >= 0 {
		cfg.ReplaySamplingRate = int(v)
	}
	if v, err := s.cfg.Int(ctx, cfgReplayMaxMinutes, &channelID); err == nil && v >= 0 {
		cfg.ReplayMaxMinutes = int(v)
	}
	return cfg
}
