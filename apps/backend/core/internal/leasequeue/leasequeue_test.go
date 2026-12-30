package leasequeue

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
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

	sending, panicked := log.Named("sending"), log.Named("queue send panicked")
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
}
