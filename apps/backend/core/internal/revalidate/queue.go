package revalidate

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
)

// Tuning for the rebuild worker - conservative by default, so a big backlog drains steadily instead of stampeding the renderer
const (
	rebuildMaxAttempts  = 4
	rebuildLeaseSeconds = 120
	rebuildBackoffSecs  = 30
	rebuildWarmBudget   = (rebuildLeaseSeconds - 20) * time.Second
)

// The durable, coalescing rebuild queue - producers Enqueue paths instantly, and the cache-rebuild scheduler job drains it through ProcessDue with bounded concurrency, retries and at-least-once lease semantics
type Queue struct {
	q      *db.Queries
	client *Client
}

func NewQueue(q *db.Queries, client *Client) *Queue { return &Queue{q: q, client: client} }

func dedupKey(surface, path string) string { return surface + "|" + path }

// Adds one rebuild task, with a duplicate PENDING task for the same surface and path coalesced by the partial unique index - returns whether a new task was actually inserted
func (qu *Queue) Enqueue(ctx context.Context, surface, path string, tags []string, reason string) (bool, error) {
	if qu == nil || path == "" {
		return false, nil
	}
	n, err := qu.q.EnqueueRebuildTask(ctx, db.EnqueueRebuildTaskParams{
		Surface:  surface,
		Path:     path,
		Tags:     nonNil(tags),
		Reason:   reason,
		DedupKey: dedupKey(surface, path),
	})
	return n > 0, err
}

// Enqueues many tasks for one surface and records a single activity-log entry, returning the count submitted
func (qu *Queue) EnqueuePaths(ctx context.Context, surface string, paths, tags []string, reason string, actor *uuid.UUID) (int, error) {
	if qu == nil {
		return 0, nil
	}
	n := 0
	for _, p := range paths {
		if p == "" {
			continue
		}
		inserted, err := qu.Enqueue(ctx, surface, p, tags, reason)
		if err != nil {
			return n, err
		}
		if inserted {
			n++
		}
	}
	if n > 0 && qu.client != nil && qu.client.store != nil {
		// Log a SUMMARY only - the per-task table holds the individual paths, so recording the whole slice here would bloat one row at bulk scale
		err := qu.client.store.Record(ctx, LogEntry{
			Surface: surface,
			Reason:  fmt.Sprintf("queued %d path(s) for rebuild: %s", n, reason),
			ActorID: actor,
		})
		applog.Survived(ctx, err, "cache rebuild queued, its line in the activity log was not written", "surface", surface, "paths", n)
	}
	return n, nil
}

// The claim and the record of each task's outcome run on a bounded context, so a statement waiting on a lock costs this pass and not the job's whole run
func (qu *Queue) claim(ctx context.Context, batch int) ([]db.CacheRebuildTask, error) {
	ctx, cancel := dbconn.Bound(ctx)
	defer cancel()
	return qu.q.ClaimDueRebuildTasks(ctx, db.ClaimDueRebuildTasksParams{
		LeaseSeconds: rebuildLeaseSeconds,
		BatchSize:    int32(batch),
	})
}

// Claims a batch of due tasks and warms them with bounded concurrency, returning how many were processed - called by the cache-rebuild job
func (qu *Queue) ProcessDue(ctx context.Context, batch, concurrency int) (int, error) {
	if qu == nil {
		return 0, nil
	}
	if concurrency < 1 {
		concurrency = 1
	}
	tasks, err := qu.claim(ctx, batch)
	if err != nil || len(tasks) == 0 {
		return 0, err
	}
	// The queue is drained by the cache-rebuild job, whose run id the context already carries; drained by anything else, the pass gets one of its own
	if applog.Value(ctx, "run_id") == "" && applog.RequestID(ctx) == "" {
		ctx = applog.NewRun(ctx, "revalidate")
	}
	warmCtx, cancel := context.WithTimeout(ctx, rebuildWarmBudget)
	defer cancel()
	sem := make(chan struct{}, concurrency)
	var wg sync.WaitGroup
	// A warm failure is normal - it retries with backoff and eventually dead-letters. The BOOKKEEPING write failing is not: a dropped FailRebuildTask never increments attempts, so the dead-letter branch becomes unreachable and a permanently broken path is re-warmed forever, while a dropped MarkRebuildTaskDone re-warms a page that already succeeded. Those go back to the scheduler; warm failures don't
	var (
		mu       sync.Mutex
		bookErrs []error
	)
	for _, t := range tasks {
		wg.Add(1)
		sem <- struct{}{}
		go func(t db.CacheRebuildTask) {
			defer wg.Done()
			defer func() { <-sem }()
			ctx, warmCtx := taskScope(ctx, t), taskScope(warmCtx, t)
			defer func() {
				if rec := recover(); rec != nil {
					slog.ErrorContext(ctx, "revalidate: warm task panicked", "task_id", t.ID, "panic", rec)
				}
			}()
			record := func(err error, what string) {
				if err == nil {
					return
				}
				mu.Lock()
				bookErrs = append(bookErrs, fmt.Errorf("%s %s: %w", what, t.Path, err))
				mu.Unlock()
			}
			if warmCtx.Err() != nil {
				// Left claimed past the budget, so the lapsed lease re-offers it without spending an attempt
				return
			}
			if warmErr := qu.client.warmPath(warmCtx, t.Surface, t.Tags, t.Path); warmErr != nil {
				status := "pending" // retry with backoff …
				if int(t.Attempts) >= rebuildMaxAttempts {
					status = "failed" // … unless attempts are exhausted → dead-letter
				}
				record(dbconn.Do(ctx, func(ctx context.Context) error {
					return qu.q.FailRebuildTask(ctx, db.FailRebuildTaskParams{
						ID: t.ID, Status: status, LastError: warmErr.Error(), BackoffSeconds: rebuildBackoffSecs,
					})
				}), "mark failed")
				return
			}
			record(dbconn.Do(ctx, func(ctx context.Context) error { return qu.q.MarkRebuildTaskDone(ctx, t.ID) }), "mark done")
		}(t)
	}
	wg.Wait()
	return len(tasks), errors.Join(bookErrs...)
}

// taskScope says which task a line is about
func taskScope(ctx context.Context, t db.CacheRebuildTask) context.Context {
	return applog.With(ctx, "task_id", t.ID, "surface", t.Surface, "path", t.Path, "attempt", t.Attempts)
}

// status to number of tasks, for the admin queue panel
func (qu *Queue) Counts(ctx context.Context) (map[string]int, error) {
	rows, err := qu.q.RebuildTaskStatusCounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, r := range rows {
		out[r.Status] = int(r.Count)
	}
	return out, nil
}

// Recent returns the most-recently-touched tasks
func (qu *Queue) Recent(ctx context.Context, limit int) ([]db.CacheRebuildTask, error) {
	if limit <= 0 {
		limit = 50
	}
	return qu.q.ListRecentRebuildTasks(ctx, int32(limit))
}

// Prune deletes finished (done/failed) tasks older than the cutoff
func (qu *Queue) Prune(ctx context.Context, olderThan time.Duration) (int64, error) {
	return qu.q.DeleteFinishedRebuildTasksBefore(ctx, time.Now().Add(-olderThan))
}
