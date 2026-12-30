package safego

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

func wait(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the goroutine never finished")
	}
}

func onePanic(t *testing.T, logs *applogtest.Log, what, said string) applogtest.Record {
	t.Helper()
	lines := logs.Named("goroutine panicked")
	if len(lines) != 1 {
		t.Fatalf("want one panic record, logged:\n%s", logs)
	}
	l := lines[0]
	if l.Level != slog.LevelError || l.Text("what") != what || l.Text("panic") != said {
		t.Errorf("the record reads level=%s what=%q panic=%q", l.Level, l.Text("what"), l.Text("panic"))
	}
	if !strings.Contains(l.Text("stack"), "safego_test.go") {
		t.Errorf("the stack does not reach the code that panicked:\n%s", l.Text("stack"))
	}
	return l
}

// The point of the package: the goroutine panics, the test binary - the process - is still here to say so, and the record carries the scope the context had
func TestAPanicInAGoroutineIsLoggedUnderItsScopeAndTheProcessLives(t *testing.T) {
	logs := applogtest.Capture(t)
	ctx := applog.WithRequestID(applog.With(context.Background(), "run_id", "run-7"), "req-42")

	done := make(chan struct{})
	Go(ctx, "reindex after import", func(context.Context) {
		defer close(done)
		var rows []int
		_ = rows[len(rows)+2] // a real runtime panic, the kind nobody writes on purpose
	})
	wait(t, done)

	// the deferred close runs before Recover's record is written, so give the record its moment
	deadline := time.Now().Add(5 * time.Second)
	for len(logs.Named("goroutine panicked")) == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	l := onePanic(t, logs, "reindex after import", "runtime error: index out of range [2] with length 0")
	if l.Text("request_id") != "req-42" || l.Text("run_id") != "run-7" {
		t.Errorf("the scope is not on the record: request_id=%q run_id=%q", l.Text("request_id"), l.Text("run_id"))
	}
}

func TestGoHandsTheGoroutineItsContextAndLogsNothingWhenAllIsWell(t *testing.T) {
	logs := applogtest.Capture(t)
	type key struct{}
	done := make(chan struct{})
	var got any
	Go(context.WithValue(context.Background(), key{}, "mine"), "quiet", func(ctx context.Context) {
		got = ctx.Value(key{})
		close(done)
	})
	wait(t, done)
	if got != "mine" {
		t.Errorf("the goroutine got %v for its context value", got)
	}
	if n := len(logs.Records()); n != 0 {
		t.Errorf("a goroutine that returned logged %d records:\n%s", n, logs)
	}
}

// Inside a group or a wait group the first line is the defer: the panic stops there, what was deferred before it still runs, and the others in the group finish
func TestRecoverAsTheFirstLineKeepsAGroupGoing(t *testing.T) {
	logs := applogtest.Capture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	finished := make(chan string, 2)
	wg.Go(func() {
		defer func() { finished <- "the one that panicked" }()
		defer Recover(ctx, "carrier quote")
		panic(errors.New("carrier returned nonsense"))
	})
	wg.Go(func() {
		defer Recover(ctx, "carrier quote")
		finished <- "the other"
	})
	wg.Wait()
	if len(finished) != 2 {
		t.Errorf("%d of 2 goroutines finished", len(finished))
	}
	onePanic(t, logs, "carrier quote", "carrier returned nonsense")
}

// A goroutine that owes its caller an answer says so itself: Caught logs the panic and tells the deferred function there was one
func TestCaughtTellsADeferredFunctionThereWasAPanic(t *testing.T) {
	logs := applogtest.Capture(t)
	render := func(explode bool) (err error) {
		defer func() {
			if Caught(context.Background(), "render", recover()) {
				err = errors.New("the template could not be rendered")
			}
		}()
		if explode {
			panic("index out of range [3] with length 2")
		}
		return nil
	}
	if err := render(false); err != nil {
		t.Errorf("a render that did not panic answered %v", err)
	}
	if n := len(logs.Records()); n != 0 {
		t.Errorf("no panic, yet %d records:\n%s", n, logs)
	}
	if err := render(true); err == nil || err.Error() != "the template could not be rendered" {
		t.Errorf("a render that panicked answered %v", err)
	}
	onePanic(t, logs, "render", "index out of range [3] with length 2")
}
