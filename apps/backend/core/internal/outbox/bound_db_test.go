package outbox

import (
	"context"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
)

// shortLoopLimit gives the loop's own statements a limit a test can wait out
func shortLoopLimit(t *testing.T, d time.Duration) {
	t.Helper()
	was := dbconn.LoopStatementTimeout
	dbconn.LoopStatementTimeout = d
	t.Cleanup(func() { dbconn.LoopStatementTimeout = was })
}

// The relay runs on the process's context, which has no deadline. A claim waiting on a lock - a migration, a long vacuum, a stuck transaction - used to wait as long as the lock was held,
// and every event behind it with it. Now the pass is given up, and the next one delivers
func TestAClaimThatBlocksCostsOnePassNotTheRelay(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	shortLoopLimit(t, 300*time.Millisecond)
	ctx := context.Background()
	r.enqueue(t, "waits out the lock", true)

	lock, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer lock.Rollback() // a second rollback, after the one below, answers ErrTxDone and nothing else
	if _, err := lock.ExecContext(ctx, `LOCK TABLE event_outbox IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock: %v", err)
	}

	started := time.Now()
	if n := r.DrainPending(ctx); n != 0 {
		t.Errorf("a pass that could not claim dispatched %d rows", n)
	}
	if took := time.Since(started); took > 5*time.Second {
		t.Fatalf("the pass came back after %v, want it given up at the loop's statement limit", took)
	}
	if ctx.Err() != nil {
		t.Fatal("the relay's own context was ended by one blocked claim")
	}
	if got := len(r.delivered()); got != 0 {
		t.Errorf("%d events delivered while the table was locked", got)
	}

	if err := lock.Rollback(); err != nil {
		t.Fatalf("release the lock: %v", err)
	}
	if n := r.DrainPending(ctx); n != 1 || len(r.delivered()) != 1 {
		t.Errorf("the next pass dispatched %d rows and delivered %d, want the waiting event", n, len(r.delivered()))
	}
}

// The sweep is the loop's own statement too
func TestASweepThatBlocksIsGivenUp(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	shortLoopLimit(t, 300*time.Millisecond)
	ctx := context.Background()

	lock, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer lock.Rollback() // a second rollback, after the one below, answers ErrTxDone and nothing else
	if _, err := lock.ExecContext(ctx, `LOCK TABLE event_outbox IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock: %v", err)
	}
	done := make(chan struct{})
	go func() { r.sweepDelivered(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the sweep waited on the lock past the loop's statement limit")
	}
}
