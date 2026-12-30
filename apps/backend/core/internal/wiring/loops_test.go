package wiring

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/fx"
	"go.uber.org/goleak"

	"github.com/skeletg/skelet/apps/backend/core/internal/notification"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/core/lib/safego"
)

type recordingLifecycle struct{ hooks []fx.Hook }

func (r *recordingLifecycle) Append(h fx.Hook) { r.hooks = append(r.hooks, h) }

// Guards the ordering the fx migration once broke - fx runs invokes inside fx.New, but the entrypoint keeps registering subscribers long after that, and the outbox relay marks a row delivered whether or not anyone was listening - nil services are the assertion: anything the body touches instead of deferring panics right here
func TestLoopsDeferToOnStart(t *testing.T) {
	for _, tc := range []struct {
		name   string
		invoke func(fx.Lifecycle, RootContext, BackgroundWaitGroup)
	}{
		{"server", func(lc fx.Lifecycle, rc RootContext, bg BackgroundWaitGroup) {
			startServerLoops(lc, rc, bg, nil, nil)
		}},
		{"background", func(lc fx.Lifecycle, rc RootContext, bg BackgroundWaitGroup) {
			startBackgroundLoops(lc, rc, bg, nil, nil, nil, nil, nil, nil, nil, nil, SignalsEnabled(false), nil)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var bg sync.WaitGroup
			lc := &recordingLifecycle{}

			tc.invoke(lc, RootContext{Context: context.Background()}, BackgroundWaitGroup{WaitGroup: &bg})

			if len(lc.hooks) != 1 {
				t.Fatalf("want the loops parked on one lifecycle hook, got %d", len(lc.hooks))
			}
			if lc.hooks[0].OnStart == nil {
				t.Fatal("hook has no OnStart, so the loops never start")
			}
			if lc.hooks[0].OnStop == nil {
				t.Fatal("hook has no OnStop, so nothing stops the loops before the pools close")
			}
		})
	}
}

// With the suite on, the roster prime parks beside the loops rather than running inside the invoke -
// pushing there would reach a channel service and a gRPC client during fx.New, and nil ones say so
func TestTheChannelRosterPrimeDefersToOnStart(t *testing.T) {
	var bg sync.WaitGroup
	lc := &recordingLifecycle{}

	startBackgroundLoops(lc, RootContext{Context: context.Background()}, BackgroundWaitGroup{WaitGroup: &bg},
		nil, nil, nil, nil, nil, nil, nil, nil, SignalsEnabled(true), nil)

	if len(lc.hooks) != 2 {
		t.Fatalf("want the loops and the roster prime on two hooks, got %d", len(lc.hooks))
	}
	if lc.hooks[0].OnStart == nil {
		t.Fatal("the roster prime has no OnStart, so the suite starts with no channels")
	}
}

// The OnStop half - a failed Start or a listener that never bound skips the entrypoint's drain, so fx's unwind is the only thing left
func TestLoopsStopOnLifecycleStop(t *testing.T) {
	defer goleak.VerifyNone(t)

	synctest.Test(t, func(t *testing.T) {
		var bg sync.WaitGroup
		lc := &recordingLifecycle{}
		running, stopped := make(chan struct{}), make(chan struct{})

		parkLoops(lc, RootContext{Context: context.Background()}, BackgroundWaitGroup{WaitGroup: &bg}, "test", // root ctx is never cancelled here, so only the hook's own cancel can end this loop
			safego.Loop{Name: "test", Run: func(ctx context.Context) {
				close(running)
				<-ctx.Done()
				time.Sleep(20 * time.Millisecond) // unwinds, but not instantly - a hook that cancelled without waiting would race past
				close(stopped)
			}})

		if err := lc.hooks[0].OnStart(context.Background()); err != nil {
			t.Fatalf("OnStart: %v", err)
		}
		<-running

		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := lc.hooks[0].OnStop(sctx); err != nil {
			t.Fatalf("OnStop: %v", err)
		}

		select {
		case <-stopped:
		default:
			t.Fatal("OnStop returned while a loop was still running - the pools would close under it")
		}
		bg.Wait() // the entrypoint's group has to be settled too, or its own drain would return early
	})
}

// Without Valkey the notification hub and the promotion cache relay have nothing to listen to, and return at once. A supervisor that restarts whatever
// returns would spin them for the life of the process, an Error line each time. They say they are done, and are left alone
func TestTheServerLoopsStandDownWithoutValkey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := applogtest.Capture(t)
		var bg sync.WaitGroup
		lc := &recordingLifecycle{}
		ctx, stop := context.WithCancel(t.Context())
		defer stop() // a loop still being restarted ends here, so a failure is a failure and not a test that never returns
		startServerLoops(lc, RootContext{Context: ctx}, BackgroundWaitGroup{WaitGroup: &bg}, notification.NewHub(nil), &promotion.Service{})
		if err := lc.hooks[0].OnStart(t.Context()); err != nil {
			t.Fatalf("OnStart: %v", err)
		}
		gone := make(chan struct{})
		go func() { bg.Wait(); close(gone) }()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		select {
		case <-gone:
		default:
			t.Error("ten minutes on, a loop with nothing to do is still being kept")
		}

		if n := len(logs.At(slog.LevelError)); n != 0 {
			t.Errorf("%d Error lines from loops that had nothing to do:\n%s", n, logs)
		}
		if n := len(logs.Named("background loop restarting")); n != 0 {
			t.Errorf("an idle loop was restarted %d times", n)
		}
		var stood []string
		for _, rec := range logs.Named("background loop has nothing to do in this process") {
			stood = append(stood, rec.Text("loop"))
		}
		slices.Sort(stood)
		if !slices.Equal(stood, []string{"notification hub", "promotion cache relay"}) {
			t.Errorf("stood down: %v, want both loops, each once", stood)
		}
	})
}

// A loop that panics is started again by name, and the others parked beside it are not disturbed
func TestAParkedLoopThatPanicsIsStartedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := applogtest.Capture(t)
		var bg sync.WaitGroup
		var mu sync.Mutex
		runs := map[string]int{}
		ran := func(name string) int {
			mu.Lock()
			defer mu.Unlock()
			runs[name]++
			return runs[name]
		}
		ctx, stop := context.WithCancel(t.Context())
		lc := &recordingLifecycle{}
		parkLoops(lc, RootContext{Context: ctx}, BackgroundWaitGroup{WaitGroup: &bg}, "test",
			safego.Loop{Name: "outbox", Run: func(ctx context.Context) {
				if ran("outbox") == 1 {
					panic("a row with no payload")
				}
				<-ctx.Done()
			}},
			safego.Loop{Name: "scheduler", Run: func(ctx context.Context) {
				ran("scheduler")
				<-ctx.Done()
			}},
		)
		if err := lc.hooks[0].OnStart(t.Context()); err != nil {
			t.Fatalf("OnStart: %v", err)
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		stop()
		bg.Wait()

		mu.Lock()
		defer mu.Unlock()
		if runs["outbox"] != 2 || runs["scheduler"] != 1 {
			t.Errorf("runs: %v, want the outbox started again and the scheduler left running", runs)
		}
		panics := logs.Named("goroutine panicked")
		if len(panics) != 1 || panics[0].Text("loop") != "outbox" || panics[0].Text("loops") != "test" {
			t.Errorf("want one panic record naming the loop and its group; logged:\n%s", logs)
		}
	})
}

func probeWorker() (int, string) {
	rec := httptest.NewRecorder()
	workerHealth(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

// A worker serves nothing, so its probe answers for its loops. One that has stopped coming round turns it 503 and is named with how long it has been
// silent; the others, the loops with no limit and a loop that comes round again do not
func TestTheWorkersProbeNamesALoopThatHasStalled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := applogtest.Capture(t)
		var bg sync.WaitGroup
		ctx, stop := context.WithCancel(t.Context())
		defer func() { stop(); bg.Wait() }()
		wedged := make(chan struct{})
		release := make(chan struct{})
		lc := &recordingLifecycle{}
		parkLoops(lc, RootContext{Context: ctx}, BackgroundWaitGroup{WaitGroup: &bg}, "test",
			safego.Loop{Name: "scheduler", Stall: 5 * time.Minute, Run: func(ctx context.Context) {
				for ctx.Err() == nil {
					safego.Beat(ctx)
					select {
					case <-ctx.Done():
					case <-time.After(15 * time.Second):
					}
				}
			}},
			safego.Loop{Name: "outbox", Stall: 15 * time.Minute, Run: func(ctx context.Context) {
				for ctx.Err() == nil {
					safego.Beat(ctx)
					select {
					case <-ctx.Done():
					case <-wedged: // a claim that never returns
						select {
						case <-ctx.Done():
						case <-release:
						}
					case <-time.After(time.Second):
					}
				}
			}},
			safego.Loop{Name: "notification hub", Run: func(ctx context.Context) { <-ctx.Done() }}, // no limit: it blocks on a subscription
		)
		if err := lc.hooks[0].OnStart(t.Context()); err != nil {
			t.Fatalf("OnStart: %v", err)
		}

		time.Sleep(time.Hour)
		synctest.Wait()
		if code, body := probeWorker(); code != http.StatusOK || body != "ok" {
			t.Fatalf("an hour of loops coming round answered %d %q", code, body)
		}

		wedged <- struct{}{}
		time.Sleep(14 * time.Minute)
		synctest.Wait()
		if code, body := probeWorker(); code != http.StatusOK {
			t.Fatalf("inside the outbox's limit the probe answered %d %q", code, body)
		}
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		code, body := probeWorker()
		if code != http.StatusServiceUnavailable || body != "stalled: outbox (16m0s)" {
			t.Fatalf("with the outbox wedged for 16 minutes the probe answered %d %q", code, body)
		}
		if warned := logs.Named("worker health check failed"); len(warned) != 1 || warned[0].Level != slog.LevelWarn || warned[0].Text("stalled") != body {
			t.Errorf("want the failed probe logged once, with what it answered; logged:\n%s", logs)
		}

		release <- struct{}{}
		synctest.Wait()
		if code, body := probeWorker(); code != http.StatusOK || body != "ok" {
			t.Errorf("once the outbox came round again the probe answered %d %q", code, body)
		}
	})
}
