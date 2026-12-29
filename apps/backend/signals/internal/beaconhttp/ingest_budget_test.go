package beaconhttp

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/ratelimit"
	"github.com/skeletg/skelet/apps/backend/signals/internal/experiment"
)

const (
	aBatch  = `{"events":[{"type":"page_view"}]}`
	aRecord = `{"aid":"a1b2c3d4e5f60718","sid":"s1","seq":0,"events":[]}`
	aCrawl  = `{"path":"/","ua":"Googlebot/2.1 (+http://www.google.com/bot.html)"}`
)

// The tracker as it runs with RATE_LIMIT_ENABLED unset: the limiter the switch governs has a rate of 0 and admits
// everything, and the ingest budget counts for real
func budgetedTracker(t *testing.T, rate func() int) trackerKit {
	t.Helper()
	k := trackerKit{lens: &fakeLens{}, bots: &bots{}, signer: newSigner(t)}
	k.h = Tracker(TrackerOptions{
		Channels: channels{}, Lens: k.lens, Experiments: experiments{[]experiment.Experiment{}}, Segments: segments{},
		Geo: noGeo{}, Rollup: k.bots, Customers: k.signer.Verifier(),
		Limiter:       ratelimit.NewMemory(0, time.Minute),
		IngestLimiter: ratelimit.NewMemory(0, time.Minute),
		IngestRate:    func(context.Context) int { return rate() },
	})
	return k
}

// With rate limiting off, which is how it ships, nothing counted what an address sent to the two routes that store it
func TestTheIngestBudgetHoldsWithRateLimitingOff(t *testing.T) {
	k := budgetedTracker(t, func() int { return 300 })

	for i := range 320 {
		if w := do(k.h, http.MethodPost, "/t/collect", activeCh.String(), aBatch); w.Code != http.StatusNoContent {
			t.Fatalf("collect %d answered %d, want 204 whether or not it was kept", i+1, w.Code)
		}
	}
	if k.lens.calls != 300 {
		t.Fatalf("%d of 320 batches from one address were ingested in a minute, want 300", k.lens.calls)
	}
	// Replay has a count of its own: a visitor who has sent a minute's events can still send that minute's recording
	for range 320 {
		do(k.h, http.MethodPost, "/t/rec", activeCh.String(), aRecord)
	}
	if k.lens.calls != 600 {
		t.Errorf("%d replay chunks of 320 were ingested, want 300", k.lens.calls-300)
	}
}

func TestAnIngestBudgetOfZeroIsNoLimit(t *testing.T) {
	k := budgetedTracker(t, func() int { return 0 })
	for range 1000 {
		do(k.h, http.MethodPost, "/t/collect", activeCh.String(), aBatch)
	}
	if k.lens.calls != 1000 {
		t.Errorf("%d of 1000 batches ingested with the budget at 0, want all", k.lens.calls)
	}
}

// The rate is asked on every request, so an admin's change applies to the minute already running
func TestTheIngestBudgetFollowsItsSetting(t *testing.T) {
	rate := 2
	k := budgetedTracker(t, func() int { return rate })
	for range 5 {
		do(k.h, http.MethodPost, "/t/collect", activeCh.String(), aBatch)
	}
	if k.lens.calls != 2 {
		t.Fatalf("%d ingested on a budget of 2", k.lens.calls)
	}
	rate = 10
	for range 10 {
		do(k.h, http.MethodPost, "/t/collect", activeCh.String(), aBatch)
	}
	if k.lens.calls != 7 {
		t.Errorf("%d ingested after the budget went from 2 to 10, want 7: the five already sent still count", k.lens.calls)
	}
}

// The tracker never shows a shopper an error: what is over the budget is dropped with the 204 every beacon gets
func TestOverTheIngestBudgetAnswers204(t *testing.T) {
	k := newTracker(t, nil, nil)
	k.ingest.deny = true
	for _, route := range []struct{ path, body string }{{"/t/collect", aBatch}, {"/t/rec", aRecord}} {
		if w := do(k.h, http.MethodPost, route.path, activeCh.String(), route.body); w.Code != http.StatusNoContent || w.Body.Len() != 0 {
			t.Errorf("%s over budget: %d %q, want an empty 204", route.path, w.Code, w.Body.String())
		}
	}
	if k.lens.calls != 0 {
		t.Error("a request over the budget was ingested")
	}
	if got := k.ingest.asked; len(got) != 2 || !strings.HasPrefix(got[0], "ingest:collect:") || !strings.HasPrefix(got[1], "ingest:rec:") {
		t.Errorf("budget keys = %v, want one count per route", got)
	}
	if got := k.ingest.rates; len(got) != 2 || got[0] != 300 || got[1] != 300 {
		t.Errorf("asked at the rates %v, want the setting's 300 both times", got)
	}
	if len(k.limiter.asked) != 0 {
		t.Errorf("the two storing routes also asked the limiter the switch governs: %v", k.limiter.asked)
	}
}

// The three routes that only read or count are as they were: metered when RATE_LIMIT_ENABLED is set, and not otherwise
func TestTheOtherTrackerRoutesStillFollowTheSwitch(t *testing.T) {
	// Off: an ingest budget of 1 is nothing to them
	off := budgetedTracker(t, func() int { return 1 })
	for i := range 50 {
		if w := do(off.h, http.MethodGet, "/t/config", activeCh.String(), ""); w.Code != http.StatusOK {
			t.Fatalf("config request %d with rate limiting off: %d", i+1, w.Code)
		}
		if w := do(off.h, http.MethodGet, "/t/experiments", activeCh.String(), ""); w.Code != http.StatusOK {
			t.Fatalf("experiments request %d with rate limiting off: %d", i+1, w.Code)
		}
		do(off.h, http.MethodPost, "/t/crawl", activeCh.String(), aCrawl)
	}
	if len(off.bots.pages) != 50 {
		t.Errorf("%d of 50 crawl beacons counted with rate limiting off", len(off.bots.pages))
	}

	// On: they ask the switched limiter, and never the ingest budget
	on := newTracker(t, nil, nil)
	do(on.h, http.MethodGet, "/t/config", activeCh.String(), "")
	do(on.h, http.MethodGet, "/t/experiments", activeCh.String(), "")
	do(on.h, http.MethodPost, "/t/crawl", activeCh.String(), aCrawl)
	if len(on.limiter.asked) != 3 || len(on.ingest.asked) != 0 {
		t.Errorf("the switched limiter was asked %v and the ingest budget %v, want three and none", on.limiter.asked, on.ingest.asked)
	}
}

// A tracker built without the budget meters nothing on those two routes - it does not fall back to refusing
func TestATrackerWithNoIngestBudgetAdmits(t *testing.T) {
	k := trackerKit{lens: &fakeLens{}, bots: &bots{}, signer: newSigner(t)}
	k.h = Tracker(TrackerOptions{Channels: channels{}, Lens: k.lens, Geo: noGeo{}, Rollup: k.bots, Customers: k.signer.Verifier()})
	for range 5 {
		do(k.h, http.MethodPost, "/t/collect", activeCh.String(), aBatch)
	}
	if k.lens.calls != 5 {
		t.Errorf("%d of 5 ingested", k.lens.calls)
	}
}
