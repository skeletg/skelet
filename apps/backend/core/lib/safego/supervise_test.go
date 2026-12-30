package safego

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// When each run of a loop began, counted from the first. Shared with the loop's goroutine, so it is kept under a lock
type runLog struct {
	mu    sync.Mutex
	began time.Time
	at    []time.Duration
}

func (r *runLog) ran() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.began.IsZero() {
		r.began = time.Now()
	}
	r.at = append(r.at, time.Since(r.began))
	return len(r.at)
}

func (r *runLog) times() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.at)
}

// Runs Supervise inside the test's bubble, where time moves only when everything is waiting, and returns how to end it and wait it out
func supervised(t *testing.T, loop Loop) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Supervise(ctx, loop)
	}()
	return func() {
		cancel()
		<-done
	}
}

// A loop that returns while its context is live is logged by name and started again, after a pause that grows: 5, 10, 20, 40, then 60 seconds and no further
func TestALoopThatReturnsIsLoggedAndStartedAgainAfterAGrowingPause(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := applogtest.Capture(t)
		var runs runLog
		stop := supervised(t, Loop{Name: "scheduler", Run: func(context.Context) { runs.ran() }})

		time.Sleep(4 * time.Minute)
		synctest.Wait()
		stop()

		second := time.Second
		want := []time.Duration{0, 5 * second, 15 * second, 35 * second, 75 * second, 135 * second, 195 * second}
		if got := runs.times(); !slices.Equal(got, want) {
			t.Errorf("the loop ran at %v, want %v: pauses of 5, 10, 20, 40, then 60 seconds", got, want)
		}
		ended := logs.Named("background loop returned while its context was live")
		if len(ended) != len(want) || ended[0].Level != slog.LevelError || ended[0].Text("loop") != "scheduler" {
			t.Errorf("want an Error line per return, naming the loop; logged:\n%s", logs)
		}
		restarts := logs.Named("background loop restarting")
		if len(restarts) != len(want) || restarts[0].Text("after") != "5s" || restarts[4].Text("after") != "1m0s" || restarts[6].Text("after") != "1m0s" {
			t.Errorf("want a restart line per return, saying when; logged:\n%s", logs)
		}
	})
}

// A panic is the same, with the panic's own record: what, the panic, the stack
func TestALoopThatPanicsIsLoggedAndStartedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := applogtest.Capture(t)
		var runs runLog
		stop := supervised(t, Loop{Name: "outbox", Run: func(ctx context.Context) {
			if runs.ran() == 1 {
				panic("claim returned a row with no payload")
			}
			<-ctx.Done()
		}})

		time.Sleep(4 * time.Second)
		synctest.Wait()
		if n := len(runs.times()); n != 1 {
			t.Fatalf("the loop ran %d times inside the 5 second pause", n)
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		stop()

		if n := len(runs.times()); n != 2 {
			t.Errorf("the loop ran %d times, want the panic and the run after it", n)
		}
		panics := logs.Named("goroutine panicked")
		if len(panics) != 1 || panics[0].Text("what") != "background loop outbox" || panics[0].Text("panic") != "claim returned a row with no payload" ||
			panics[0].Text("loop") != "outbox" || panics[0].Text("stack") == "" {
			t.Errorf("want one panic record naming the loop, with its stack; logged:\n%s", logs)
		}
		if n := len(logs.Named("background loop returned while its context was live")); n != 0 {
			t.Errorf("a panic was also logged as a return, %d times", n)
		}
		if restarts := logs.Named("background loop restarting"); len(restarts) != 1 || restarts[0].Text("after") != "5s" || restarts[0].Text("panicked") != "true" {
			t.Errorf("want one restart line for the panic; logged:\n%s", logs)
		}
	})
}

// A run that lasted a minute has settled: when it ends, the pauses start from the first again
func TestThePauseStartsOverOnceARunHasLastedAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		applogtest.Capture(t)
		var runs runLog
		stop := supervised(t, Loop{Name: "tracking queue", Run: func(context.Context) {
			if runs.ran() == 3 {
				time.Sleep(61 * time.Second) // this run held for a minute before it ended
			}
		}})

		time.Sleep(2 * time.Minute)
		synctest.Wait()
		stop()

		second := time.Second
		// 0, +5, +10, then the long run: it ends at 76s, and the pause after it is 5 seconds again, not 20
		want := []time.Duration{0, 5 * second, 15 * second, 81 * second, 91 * second, 111 * second}
		if got := runs.times(); !slices.Equal(got, want) {
			t.Errorf("the loop ran at %v, want %v", got, want)
		}
	})
}

// A loop with nothing to do in this process says so and is left alone: no restart and no Error line
func TestALoopThatIsDoneIsNotStartedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := applogtest.Capture(t)
		var runs runLog
		Supervise(t.Context(), Loop{Name: "notification hub", Run: func(ctx context.Context) {
			runs.ran()
			Done(ctx) // no Valkey to subscribe to
		}}) // returns, or the bubble reports the deadlock

		if n := len(runs.times()); n != 1 {
			t.Errorf("the loop ran %d times", n)
		}
		if n := len(logs.At(slog.LevelError)); n != 0 {
			t.Errorf("a loop that was done logged %d errors:\n%s", n, logs)
		}
		if said := logs.Named("background loop has nothing to do in this process"); len(said) != 1 || said[0].Text("loop") != "notification hub" {
			t.Errorf("want one line saying which loop stood down; logged:\n%s", logs)
		}
	})
}

// A loop that ends because its context did is a clean stop: nothing is logged and nothing restarts
func TestALoopThatEndsWithItsContextIsACleanStop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logs := applogtest.Capture(t)
		var runs runLog
		stop := supervised(t, Loop{Name: "webhook queue", Run: func(ctx context.Context) {
			runs.ran()
			<-ctx.Done()
		}})
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		stop()

		if n := len(runs.times()); n != 1 {
			t.Errorf("the loop ran %d times", n)
		}
		if n := len(logs.Records()); n != 0 {
			t.Errorf("a clean stop logged %d records:\n%s", n, logs)
		}
	})
}

// A loop that is cut during the pause before its restart does not run again
func TestALoopWaitingToRestartStopsWithItsContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		applogtest.Capture(t)
		var runs runLog
		stop := supervised(t, Loop{Name: "data transfer", Run: func(context.Context) { runs.ran() }})
		time.Sleep(2 * time.Second) // inside the first pause
		synctest.Wait()
		stop()
		if n := len(runs.times()); n != 1 {
			t.Errorf("the loop ran %d times, want only the run before the stop", n)
		}
	})
}

// Code a loop shares with a request can say Done freely: outside a supervised loop it does nothing
func TestDoneOutsideASupervisedLoopDoesNothing(t *testing.T) {
	Done(context.Background())
}
