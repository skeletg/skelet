package safego

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// A Loop is a background loop a process keeps running for as long as it lives: the scheduler, a queue's worker, the outbox relay
type Loop struct {
	Name string
	Run  func(context.Context)
	// How long the loop may go without a Beat before Stalled lists it. 0 is a loop with no pass to count - one that blocks on a subscription - and is never listed
	Stall time.Duration
}

// The pauses between restarts: a loop that keeps ending is not spun, and one that ran a minute before it ended starts over from the first
var restartPauses = []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, time.Minute}

const settledAfter = time.Minute

type loopState struct {
	name  string
	stall time.Duration

	mu   sync.Mutex
	beat time.Time
	done bool
}

type loopKey struct{}

// The loops under Supervise in this process right now, for Stalled
var (
	loopsMu sync.Mutex
	loops   = map[*loopState]struct{}{}
)

// Supervise runs loop until ctx ends, and blocks while it does. A loop is not supposed to return while its context is live: when it does, or panics, that is
// logged at Error with the loop's name and the loop is started again after a pause - 5, 10, 20, 40, then 60 seconds, from the top again once a run has lasted
// a minute. A loop that has nothing to do in this process calls Done before it returns, and is left alone.
//
// Every record the loop writes carries its name as `loop`
func Supervise(ctx context.Context, loop Loop) {
	st := &loopState{name: loop.Name, stall: loop.Stall, beat: time.Now()} // the clock starts now, so a slow first pass is not a stall
	loopsMu.Lock()
	loops[st] = struct{}{}
	loopsMu.Unlock()
	defer func() {
		loopsMu.Lock()
		delete(loops, st)
		loopsMu.Unlock()
	}()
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

// Beat says a supervised loop has come round: it claimed, or polled, or renewed what it holds. It is about the loop being alive, not about the pass having
// found work or its dependency having answered - a database that is down is the database's outage, and restarting the worker over it would fix nothing.
// Called with any other context it does nothing, so code a loop shares with a request can call it freely
func Beat(ctx context.Context) {
	if st, ok := ctx.Value(loopKey{}).(*loopState); ok {
		st.mu.Lock()
		st.beat = time.Now()
		st.mu.Unlock()
	}
}

// Done says a supervised loop has nothing to do in this process - no Valkey to subscribe to, a feature switched off - and is about to return: Supervise does
// not start it again, and it is never listed as stalled. Called with any other context it does nothing
func Done(ctx context.Context) {
	if st, ok := ctx.Value(loopKey{}).(*loopState); ok {
		st.mu.Lock()
		st.done = true
		st.mu.Unlock()
	}
}

// A LoopState is one loop that has gone longer than its limit without a Beat
type LoopState struct {
	Name     string
	LastBeat time.Time
	Silent   time.Duration // how long since, at the time asked about
	Limit    time.Duration
}

// Stalled lists the supervised loops that have not come round within their limit, by name. A loop with no limit, one that called Done and one whose
// Supervise has returned are never listed. A loop that keeps panicking before its first Beat is: it is being restarted, and getting nowhere
func Stalled(at time.Time) []LoopState {
	loopsMu.Lock()
	defer loopsMu.Unlock()
	var out []LoopState
	for st := range loops {
		st.mu.Lock()
		if silent := at.Sub(st.beat); st.stall > 0 && !st.done && silent > st.stall {
			out = append(out, LoopState{Name: st.name, LastBeat: st.beat, Silent: silent, Limit: st.stall})
		}
		st.mu.Unlock()
	}
	slices.SortFunc(out, func(a, b LoopState) int { return strings.Compare(a.Name, b.Name) })
	return out
}
