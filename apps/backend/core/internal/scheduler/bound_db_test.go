package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
)

// The scheduler's tick runs on the process's context, which has no deadline: a claim waiting on a lock used to stop every job from starting for as long as the lock was held.
// Now the tick is given up at the loop's statement limit, and the next one claims
func TestATickWhoseClaimBlocksReturnsAndTheNextOneRuns(t *testing.T) {
	svc, conn, _ := newDBService(t)
	was := dbconn.LoopStatementTimeout
	dbconn.LoopStatementTimeout = 300 * time.Millisecond
	t.Cleanup(func() { dbconn.LoopStatementTimeout = was })
	ctx := context.Background()

	name := "test-tick-blocked-" + uuid.NewString()
	ran := make(chan struct{})
	svc.Register(name, "@every 1h", "test", func(context.Context) error {
		close(ran)
		return nil
	})
	if err := svc.Seed(ctx); err != nil {
		t.Fatalf("seed: %v", err)
	}
	t.Cleanup(func() {
		svc.runWG.Wait()
		_, _ = conn.Exec(`DELETE FROM scheduled_jobs WHERE name = $1`, name)
	})
	markDue(t, conn, name)

	lock, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer lock.Rollback() // a second rollback, after the one below, answers ErrTxDone and nothing else
	if _, err := lock.ExecContext(ctx, `LOCK TABLE scheduled_jobs IN ACCESS EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock: %v", err)
	}

	tickReturns(t, svc, ctx) // fails the test when the tick is still waiting after five seconds
	select {
	case <-ran:
		t.Fatal("the job ran while its table was locked")
	default:
	}

	if err := lock.Rollback(); err != nil {
		t.Fatalf("release the lock: %v", err)
	}
	waitFor(t, 10*time.Second, "the job was never claimed once the lock was let go", func() bool {
		tickReturns(t, svc, ctx)
		select {
		case <-ran:
			return true
		default:
			return false
		}
	})
}
