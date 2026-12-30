package safego

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// A Loop is a background loop a process keeps running for as long as it lives: the scheduler, a queue's worker, the outbox relay
type Loop struct {
	Name string
	Run  func(context.Context)
}

// The pauses between restarts: a loop that keeps ending is not spun, and one that ran a minute before it ended starts over from the first
var restartPauses = []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, time.Minute}

const settledAfter = time.Minute

type loopState struct {
	name string

	mu   sync.Mutex
	done bool
}

type loopKey struct{}

// Supervise runs loop until ctx ends, and blocks while it does. A loop is not supposed to return while its context is live: when it does, or panics, that is
// logged at Error with the loop's name and the loop is started again after a pause - 5, 10, 20, 40, then 60 seconds, from the top again once a run has lasted
// a minute. A loop that has nothing to do in this process calls Done before it returns, and is left alone.
//
// Every record the loop writes carries its name as `loop`
func Supervise(ctx context.Context, loop Loop) {
	st := &loopState{name: loop.Name}
	ctx = context.WithValue(applog.With(ctx, "loop", loop.Name), loopKey{}, st)
	rung := 0
	for {
		started := time.Now()
		panicked := runOnce(ctx, loop)
		if ctx.Err() != nil {
			return
		}
		if st.finished() {
			slog.InfoContext(ctx, "background loop has nothing to do in this process")
			return
		}
		if time.Since(started) >= settledAfter {
			rung = 0
		}
		pause := restartPauses[rung]
		if rung < len(restartPauses)-1 {
			rung++
		}
		if !panicked { // a panic has its own record, with the stack
			slog.ErrorContext(ctx, "background loop returned while its context was live")
		}
		slog.ErrorContext(ctx, "background loop restarting", "after", pause.String(), "panicked", panicked)
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

func runOnce(ctx context.Context, loop Loop) (panicked bool) {
	defer func() {
		panicked = Caught(ctx, "background loop "+loop.Name, recover())
	}()
	loop.Run(ctx)
	return false
}

func (s *loopState) finished() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.done
}

// Done says a supervised loop has nothing to do in this process - no Valkey to subscribe to, a feature switched off - and is about to return: Supervise does
// not start it again. Called with any other context it does nothing
func Done(ctx context.Context) {
	if st, ok := ctx.Value(loopKey{}).(*loopState); ok {
		st.mu.Lock()
		st.done = true
		st.mu.Unlock()
	}
}
