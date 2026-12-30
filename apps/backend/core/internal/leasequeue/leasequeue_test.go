package leasequeue

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
)

func TestRetryWalksTheLadderThenGivesUp(t *testing.T) {
	ladder := []time.Duration{time.Second, time.Minute}
	for attempts, want := range map[int32]time.Duration{0: time.Second, 1: time.Second, 2: time.Minute} {
		if got, ok := Retry(attempts, ladder); !ok || got != want {
			t.Errorf("attempt %d: %v %v, want %v", attempts, got, ok, want)
		}
	}
	if _, ok := Retry(3, ladder); ok {
		t.Error("the first attempt plus one per rung is the most a row gets")
	}
}

// Full batches are claimed again at once, every row is sent, and a panicking send costs only its own row
func TestRunOnceDrainsFullBatchesAndSurvivesAPanic(t *testing.T) {
	queue := []int{1, 2, 3, 4, 5}
	var sent atomic.Int32
	r := Runner[int]{
		Name: "test", Batch: 2, Lease: 60, Workers: 2,
		Claim: func(_ context.Context, batch, _ int32) ([]int, error) {
			n := min(int(batch), len(queue))
			out := queue[:n]
			queue = queue[n:]
			return out, nil
		},
		Prepare: func(context.Context, []int) func(context.Context, int) {
			return func(_ context.Context, item int) {
				if item == 3 {
					panic("mapping bug")
				}
				sent.Add(1)
			}
		},
	}
	if n := r.RunOnce(context.Background()); n != 5 || sent.Load() != 4 {
		t.Errorf("took %d and sent %d, want all 5 taken and the 4 that didn't panic sent", n, sent.Load())
	}
}

// The work on one claimed row is one run: its lines share an id no other row's have, and a send that panics is
// logged under the same id as whatever it wrote before
func TestEachClaimedRowIsARunOfItsOwn(t *testing.T) {
	log := applogtest.Capture(t)
	queue := []int{1, 2}
	r := Runner[int]{
		Name: "tracking", Batch: 5, Lease: 60, Workers: 1,
		Claim: func(context.Context, int32, int32) ([]int, error) {
			out := queue
			queue = nil
			return out, nil
		},
		Prepare: func(context.Context, []int) func(context.Context, int) {
			return func(ctx context.Context, item int) {
				slog.InfoContext(ctx, "sending", "item", item)
				if item == 2 {
					panic("mapping bug")
				}
			}
		},
	}

	r.RunOnce(context.Background())

	sending, panicked := log.Named("sending"), log.Named("goroutine panicked")
	if len(sending) != 2 || len(panicked) != 1 {
		t.Fatalf("want two sends and one panic, got:\n%s", log)
	}
	first, second := sending[0], sending[1]
	if first.Text("item") != "1" {
		first, second = second, first
	}
	if first.Text("run_id") == "" || first.Text("run") != "tracking" || first.Text("run_id") == second.Text("run_id") {
		t.Fatalf("each row needs a run id of its own, named for the queue: %+v and %+v", first, second)
	}
	if panicked[0].Text("run_id") != second.Text("run_id") || panicked[0].Level != slog.LevelError {
		t.Fatalf("the panic is not logged under the run it happened in: %+v", panicked[0])
	}
	if panicked[0].Text("what") != "queue send: tracking" || panicked[0].Text("panic") != "mapping bug" || panicked[0].Text("stack") == "" {
		t.Fatalf("the panic does not say which queue, what was said and where: %+v", panicked[0])
	}
}

func shortLoopLimit(t *testing.T, d time.Duration) {
	t.Helper()
	was := dbconn.LoopStatementTimeout
	dbconn.LoopStatementTimeout = d
	t.Cleanup(func() { dbconn.LoopStatementTimeout = was })
}

// blocks is a statement that waits on a lock: it answers only when its context ends
func blocks(ctx context.Context) error {
	<-ctx.Done()
	return ctx.Err()
}

// The queue's loop runs on the process's context, which has no deadline. A claim that waits on a lock is given up at the loop's statement limit, and the next pass claims
func TestAClaimThatBlocksCostsOnePassNotTheQueue(t *testing.T) {
	shortLoopLimit(t, 50*time.Millisecond)
	blocked := true
	var sent atomic.Int32
	r := Runner[int]{
		Name: "test", Batch: 5, Lease: 60, Workers: 1,
		Claim: func(ctx context.Context, _, _ int32) ([]int, error) {
			if blocked {
				return nil, blocks(ctx)
			}
			return []int{1, 2}, nil
		},
		Prepare: func(context.Context, []int) func(context.Context, int) {
			return func(context.Context, int) { sent.Add(1) }
		},
	}
	ctx := context.Background()
	started := time.Now()
	if n := r.RunOnce(ctx); n != 0 {
		t.Errorf("a pass that could not claim took %d rows", n)
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Fatalf("the pass came back after %v", took)
	}
	blocked = false
	if n := r.RunOnce(ctx); n != 2 || sent.Load() != 2 {
		t.Errorf("the next pass took %d and sent %d, want both rows", n, sent.Load())
	}
}

// What a batch shares is loaded under the same limit, and the rows are still handed on: each has the loop's own context to work on, not the one the load was cut on
func TestALoadThatBlocksDoesNotTakeTheRowsContextWithIt(t *testing.T) {
	shortLoopLimit(t, 50*time.Millisecond)
	queue := []int{1}
	var live atomic.Bool
	r := Runner[int]{
		Name: "test", Batch: 5, Lease: 60, Workers: 1,
		Claim: func(context.Context, int32, int32) ([]int, error) {
			out := queue
			queue = nil
			return out, nil
		},
		Prepare: func(ctx context.Context, _ []int) func(context.Context, int) {
			_ = blocks(ctx) // the parent could not be loaded in time
			return func(ctx context.Context, _ int) { live.Store(ctx.Err() == nil) }
		},
	}
	done := make(chan int, 1)
	go func() { done <- r.RunOnce(context.Background()) }()
	select {
	case n := <-done:
		if n != 1 || !live.Load() {
			t.Errorf("took %d rows, and the row's context was live: %v", n, live.Load())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the pass waited on the load past the loop's statement limit")
	}
}

// The record of a row's outcome is bounded the same way: its error goes back to the queue, which logs it and lets the lease replay the row
func TestRecordGivesUpAStatementThatBlocks(t *testing.T) {
	shortLoopLimit(t, 50*time.Millisecond)
	started := time.Now()
	err := Record(context.Background(), blocks)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("answered %v, want the limit's own error", err)
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("came back after %v", took)
	}
	if err := Record(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Errorf("a statement that answers in time failed: %v", err)
	}
}
