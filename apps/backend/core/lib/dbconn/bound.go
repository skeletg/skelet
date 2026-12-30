package dbconn

import (
	"context"
	"time"
)

// LoopStatementTimeout is how long a background loop waits on one statement of its own - a claim, a sweep, the record of an outcome - before it gives that pass up.
// A request has its operation's deadline; a loop runs on the process's context, which has none, so a claim waiting on a lock would otherwise hold its loop for as long as the lock is held.
// Thirty seconds is far above what any of these statements takes and far below how long an operator would wait before asking why nothing is being delivered.
// A variable so a test can shorten it
var LoopStatementTimeout = 30 * time.Second

// Bound is the context a background loop issues one statement of its own on: ctx, ended after LoopStatementTimeout. The statement is cancelled on the server when it ends (Connect), and
// the loop goes on to its next pass. It is for the loop's bookkeeping, not for the work a pass was claimed to do, which has limits of its own
func Bound(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, LoopStatementTimeout)
}

// Do runs one statement under Bound, for the ones that answer nothing but an error
func Do(ctx context.Context, statement func(ctx context.Context) error) error {
	ctx, cancel := Bound(ctx)
	defer cancel()
	return statement(ctx)
}
