package lens

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
)

// The spine as Lens sees it - appends and identity stitches captured, and a grid read that can be made to fail
type fakeSpine struct {
	analytics.SpineStore
	mu         sync.Mutex
	events     []analytics.SpineEvent
	identities []uuid.UUID
	gridErr    error
}

func (f *fakeSpine) AppendEvent(_ context.Context, e analytics.SpineEvent) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
	return true, nil
}

func (f *fakeSpine) AppendEvents(ctx context.Context, es []analytics.SpineEvent) error {
	for _, e := range es {
		_, _ = f.AppendEvent(ctx, e)
	}
	return nil
}

func (f *fakeSpine) UpsertIdentity(_ context.Context, _ string, customerID, _ uuid.UUID) error {
	f.identities = append(f.identities, customerID)
	return nil
}

func (f *fakeSpine) LensPagesGridFromEvents(context.Context, uuid.UUID, time.Time) (map[string]analytics.LensGridTotals, error) {
	return nil, f.gridErr
}

func (f *fakeSpine) LensCellsFromEvents(context.Context, uuid.UUID, string, string, string, string, time.Time) ([]analytics.LensCellCount, error) {
	return nil, nil
}

func (f *fakeSpine) LensElementsFromEvents(context.Context, uuid.UUID, string, string, int32, time.Time) ([]analytics.LensElementCount, error) {
	return nil, nil
}

func (f *fakeSpine) named(name string) []analytics.SpineEvent {
	var out []analytics.SpineEvent
	for _, e := range f.events {
		if e.EventName == name {
			out = append(out, e)
		}
	}
	return out
}

func TestIdentifyStitchesOnlyTheVerifiedSession(t *testing.T) {
	spine := &fakeSpine{}
	svc := NewService(nil, analytics.NewRecorder(nil, spine), nil, nil)
	identify := Batch{AnonID: "anon-1", Events: []Event{{Type: analytics.EventIdentify}}}
	svc.Ingest(context.Background(), uuid.New(), "anon-1", analytics.Hit{}, identify, uuid.Nil)
	if len(spine.identities) != 0 {
		t.Fatal("an identify with no verified session stitched the visitor")
	}
	cust := uuid.New()
	svc.Ingest(context.Background(), uuid.New(), "anon-1", analytics.Hit{}, identify, cust)
	if len(spine.identities) != 1 || spine.identities[0] != cust {
		t.Fatalf("stitched %v, want the verified customer", spine.identities)
	}
}

func TestEventsWithoutAPagePathNeverReachTheSpine(t *testing.T) {
	spine := &fakeSpine{}
	svc := NewService(nil, analytics.NewRecorder(nil, spine), nil, nil)
	svc.Ingest(context.Background(), uuid.New(), "anon-1", analytics.Hit{}, Batch{Events: []Event{
		{Type: analytics.EventPageView, PageKey: "/ok?utm=1", Viewport: "mobile"},
		{Type: analytics.EventPageView, PageKey: "https://evil.example/"},
		{Type: analytics.EventPageView, PageKey: "/" + strings.Repeat("a", 600)},
		{Type: "click", PageKey: "/ok", Viewport: "fridge", X: 5, Y: 5},
	}}, uuid.Nil)
	views := spine.named(analytics.EventPageView)
	if len(views) != 1 || views[0].Props["page_key"] != "/ok" {
		t.Fatalf("page views on the spine = %v, want only /ok, query stripped", views)
	}
	if cells := spine.named("lens_cell"); len(cells) != 0 {
		t.Errorf("a click with an unknown viewport became a heatmap cell: %v", cells)
	}
}

func TestCleanBoundsEveryTrackerField(t *testing.T) {
	e := Event{
		Type: "click", PageKey: "/p", Viewport: "desktop",
		ID: strings.Repeat("i", 200), Title: strings.Repeat("t", 1000), Referrer: strings.Repeat("r", 2000),
		Selector: strings.Repeat("s", 1000), Text: "a" + strings.Repeat("ü", 200), Name: strings.Repeat("n", 200),
		State: strings.Repeat("x", 200), LayoutHash: "../../etc", Props: map[string]any{"big": strings.Repeat("p", 5000)},
	}
	if !clean(&e) {
		t.Fatal("a click on a real page was dropped")
	}
	for name, got := range map[string]int{"id": len(e.ID), "title": len(e.Title), "referrer": len(e.Referrer), "selector": len(e.Selector), "text": len(e.Text), "name": len(e.Name), "state": len(e.State)} {
		if got > maxReferrer {
			t.Errorf("%s kept %d bytes", name, got)
		}
	}
	if !utf8.ValidString(e.Text) || len(e.Text) > maxText {
		t.Errorf("text = %d bytes, valid UTF-8 %v", len(e.Text), utf8.ValidString(e.Text))
	}
	if e.LayoutHash != "" || e.Props != nil {
		t.Errorf("layout hash %q and props %v should be dropped", e.LayoutHash, e.Props)
	}
	if !clean(&Event{Type: analytics.EventIdentify}) {
		t.Error("identify carries no page and must still pass")
	}
}

func TestBrowserTimesDontPickTheRollupDay(t *testing.T) {
	spine := &fakeSpine{}
	svc := NewService(nil, analytics.NewRecorder(nil, spine), nil, nil)
	svc.Ingest(context.Background(), uuid.New(), "anon-1", analytics.Hit{}, Batch{Events: []Event{
		{ID: "e1", Type: analytics.EventPageView, PageKey: "/", Viewport: "desktop", TS: time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()},
	}}, uuid.Nil)
	for _, e := range spine.events {
		if e.OccurredAt.Year() == 2001 {
			t.Errorf("%s kept its browser-claimed day", e.EventName)
		}
	}
}

func TestOverviewSurfacesAFailedRead(t *testing.T) {
	conn := lensDB(t)
	spine := &fakeSpine{gridErr: errors.New("clickhouse down")}
	svc := NewService(signalsdbNew(conn), analytics.NewRecorder(nil, spine), nil, nil)
	if _, err := svc.Overview(context.Background(), uuid.New(), time.Now().AddDate(0, 0, -7)); err == nil {
		t.Fatal("the overview answered zeros while the grid read failed")
	}
}

func TestTheTrackingPlanHoldsAtIngest(t *testing.T) {
	spine := &fakeSpine{}
	svc := NewService(nil, analytics.NewRecorder(nil, spine), nil, nil)
	svc.Ingest(context.Background(), uuid.New(), "anon-1", analytics.Hit{}, Batch{Events: []Event{
		{ID: "v", Type: analytics.EventPageView, PageKey: "/", Props: map[string]any{"is_bot": false, "revenue_cents": 5000, "sku": "TEE"}},
		{ID: "c", Type: analytics.EventCustom, PageKey: "/", Name: "Size guide", Props: map[string]any{"name": "purchase", "page_key": "/checkout", "action": "expand"}},
		{ID: "x", Type: analytics.EventCustom, PageKey: "/", Name: "$made_up"},
	}}, uuid.Nil)
	views := spine.named(analytics.EventPageView)
	if len(views) != 1 || views[0].Props["sku"] != "TEE" || views[0].Props["revenue_cents"] != nil || views[0].Props["is_bot"] != nil {
		t.Fatalf("page view props = %v, want sku kept and the server's keys stripped", views)
	}
	custom := spine.named(analytics.EventCustom)
	if len(custom) != 1 {
		t.Fatalf("custom events = %v, want the interaction only, the unplanned $ event dropped", custom)
	}
	if p := custom[0].Props; p["name"] != "Size guide" || p["page_key"] != "/" || p["action"] != "expand" {
		t.Fatalf("interaction props = %v, want the browser unable to rename it or move its page", p)
	}
}

// The tracker is told whether Lens is on and who is in the sample. The server holds to both, with the tracker's own arithmetic
func TestLensOffAndTheSampleHoldAtIngest(t *testing.T) {
	// What sampleBucket in storefront-core's analytics/visitor.ts answers for the same ids - the two must not drift
	for id, want := range map[string]int{"": 61, "a": 20, "anon-1": 41, "3f2b9c1e-7a4d-4e0b-9c55-0d6a1b2c3d4e": 60, "žluťoučký": 16} {
		if got := sampleBucket(id); got != want {
			t.Errorf("sampleBucket(%q) = %d, want the tracker's %d", id, got, want)
		}
	}
	view := Batch{Events: []Event{{ID: "v", Type: analytics.EventPageView, PageKey: "/"}}}
	for name, tc := range map[string]struct {
		settings map[string]string
		anon     string
		want     int
	}{
		"Lens off stores nothing":            {map[string]string{cfgEnabled: "false"}, "anon-1", 0},
		"inside the sample":                  {map[string]string{cfgSamplingRate: "42"}, "anon-1", 1},
		"outside it":                         {map[string]string{cfgSamplingRate: "41"}, "anon-1", 0},
		"a sample of nobody":                 {map[string]string{cfgSamplingRate: "0"}, "anon-1", 0},
		"everyone, a visitor with no id too": {map[string]string{cfgSamplingRate: "100"}, "", 1},
		"no id is in no smaller sample":      {map[string]string{cfgSamplingRate: "99"}, "", 0},
	} {
		spine := &fakeSpine{}
		svc := NewService(nil, analytics.NewRecorder(nil, spine), stubSettings{values: tc.settings}, nil)
		svc.Ingest(context.Background(), uuid.New(), tc.anon, analytics.Hit{}, view, uuid.Nil)
		if got := len(spine.named(analytics.EventPageView)); got != tc.want {
			t.Errorf("%s: %d page views stored, want %d", name, got, tc.want)
		}
	}
}

func TestABotIsFlaggedOnEveryWebEvent(t *testing.T) {
	spine := &fakeSpine{}
	svc := NewService(nil, analytics.NewRecorder(nil, spine), nil, nil)
	bot := analytics.Hit{IsBot: true, BotName: "Googlebot", BotCat: "search"}
	svc.Ingest(context.Background(), uuid.New(), "anon-1", bot, Batch{Events: []Event{
		{ID: "v", Type: analytics.EventPageView, PageKey: "/", Viewport: "desktop"},
		{ID: "c", Type: analytics.EventCustom, PageKey: "/", Name: analytics.EventProductFilter, Props: map[string]any{"filters": "red"}},
		{ID: "k", Type: "click", PageKey: "/", Viewport: "desktop", X: 5, Y: 5},
	}}, uuid.Nil)
	for _, name := range []string{analytics.EventPageView, analytics.EventProductFilter} {
		got := spine.named(name)
		if len(got) != 1 || got[0].Props["is_bot"] != true || got[0].Props["bot_name"] != "Googlebot" {
			t.Errorf("%s from a bot = %v, want it flagged", name, got)
		}
	}
	if cells := spine.named("lens_cell"); len(cells) != 0 {
		t.Errorf("a bot's click reached the heatmap: %v", cells)
	}
}
