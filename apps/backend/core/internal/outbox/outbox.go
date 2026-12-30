// events.Bus.Publish is fire-and-forget from a detached goroutine, so a crash between commit and the handlers finishing loses the event permanently - webhooks, search indexing and order notifications all hang off it Emitters call Enqueue INSIDE the state change's transaction, so the row commits or rolls back atomically with it The relay claims due rows under a short lease, re-materializes the concrete type, dispatches to the bus's async handlers and marks the row delivered - the claim is one UPDATE…RETURNING, so no transaction is held while subscribers run and a slow webhook can't pin a connection A crash mid-dispatch leaves the row undelivered until the lease expires, making delivery at-least-once - subscribers must tolerate replays
// Rows dispatch concurrently, so two events about one order can reach a subscriber in either order - a subscriber reads the entity's current state rather than trusting the sequence
package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
	"github.com/skeletg/skelet/apps/backend/core/lib/safego"
)

const (
	defaultPollInterval = time.Second
	claimBatchSize      = 50
	// How long a claimed row stays invisible to other claimers - must comfortably exceed the slowest dispatch path (a webhook retry chain is roughly 6 min plus HTTP timeouts)
	leaseSeconds = 600
	// Bounds concurrent dispatches so one slow subscriber can't head-of-line-block the queue, and a burst can't spawn unbounded goroutines
	dispatchWorkers = 8
	// A row that can't be dispatched (unknown type, broken payload) or whose subscribers keep failing is given up on after this many claims: it is kept as dead, with its error, out of the relay's reach
	maxAttempts        = 10
	deliveredRetention = 24 * time.Hour
	// A dead row is an operator's to read and run again. After this long nobody will, and the table is not an archive
	deadRetention = 90 * 24 * time.Hour
	// What a subscriber said can be a page of driver output. The row keeps this much of it
	maxStoredError = 2000
	cleanupEvery   = time.Hour
	// The first retry after a subscriber failure - it doubles per attempt up to the lease, where a fixed lease made a two-second mail outage cost ten minutes
	firstRetry = 30 * time.Second
)

func retryDelay(attempts int32) time.Duration {
	d := firstRetry
	for i := int32(1); i < attempts && d < leaseSeconds*time.Second; i++ {
		d *= 2
	}
	return min(d, leaseSeconds*time.Second)
}

type Outbox struct {
	queries *db.Queries
	bus     *events.Bus

	mu     sync.RWMutex
	decode map[string]func() events.Event

	pollInterval time.Duration

	// invoked when a row exhausts maxAttempts and dies - how an operator learns that a committed event's
	// side effects never ran; nil degrades to the log line alone
	deadAlert func(ctx context.Context, eventType string, rowID uuid.UUID, reason string)
}

// SetDeadAlert wires the exhaustion callback - typically the admin notification service
func (o *Outbox) SetDeadAlert(fn func(ctx context.Context, eventType string, rowID uuid.UUID, reason string)) {
	o.deadAlert = fn
}

func New(queries *db.Queries, bus *events.Bus) *Outbox {
	return &Outbox{
		queries:      queries,
		bus:          bus,
		decode:       make(map[string]func() events.Event),
		pollInterval: defaultPollInterval,
	}
}

func (o *Outbox) SetPollInterval(d time.Duration) {
	if d > 0 {
		o.pollInterval = d
	}
}

// Maps a serialized type to a constructor, so the relay hands subscribers the same pointer type a direct Publish would
// Every type passed to Enqueue must be registered at boot - Enqueue refuses unknown ones so the failure surfaces at write time, in the emitter's tx, rather than as a poisoned row at relay time
func (o *Outbox) RegisterType(eventType string, fn func() events.Event) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.decode[eventType] = fn
}

func (o *Outbox) newEvent(eventType string) (events.Event, bool) {
	o.mu.RLock()
	fn, ok := o.decode[eventType]
	o.mu.RUnlock()
	if !ok {
		return nil, false
	}
	return fn(), true
}

// Writes through the caller's transaction - the row only becomes visible to the relay when that commits, and a rollback discards it with everything else.
// The row keeps the id of the request it was written in, so what the relay and the subscribers log about it, minutes or retries later, is found by the id the caller was given
func (o *Outbox) Enqueue(ctx context.Context, sqlTx *sql.Tx, e events.Event) error {
	if _, ok := o.newEvent(e.Type()); !ok {
		return apperr.Internalf("outbox: event type %q not registered", e.Type())
	}
	payload, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("outbox: marshal %s: %w", e.Type(), err)
	}
	_, err = o.queries.WithTx(sqlTx).InsertOutboxEvent(ctx, db.InsertOutboxEventParams{
		EventType: e.Type(),
		Payload:   payload,
		RequestID: requestIDOf(ctx),
	})
	if err != nil {
		return fmt.Errorf("outbox: insert %s: %w", e.Type(), err)
	}
	return nil
}

// Polls until ctx is cancelled, then waits for in-flight dispatches to wind down on the same ctx
func (o *Outbox) Run(ctx context.Context) {
	var wg sync.WaitGroup
	defer wg.Wait()
	sem := make(chan struct{}, dispatchWorkers)

	poll := time.NewTicker(o.pollInterval)
	defer poll.Stop()
	cleanup := time.NewTicker(cleanupEvery)
	defer cleanup.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-poll.C:
			o.drainDue(ctx, &wg, sem)
		case <-cleanup.C:
			o.sweepDelivered(ctx)
		}
	}
}

// Deletes delivered rows past their retention, and dead ones past theirs. Bounded like the claim: a sweep waiting on a lock must not hold up delivery
func (o *Outbox) sweepDelivered(ctx context.Context) {
	sctx, cancel := dbconn.Bound(ctx)
	defer cancel()
	if n, err := o.queries.DeleteDeliveredOutboxBefore(sctx, time.Now().Add(-deliveredRetention)); err != nil {
		slog.ErrorContext(ctx, "outbox: cleanup failed", "err", err)
	} else if n > 0 {
		slog.InfoContext(ctx, "outbox: delivered rows swept", "count", n)
	}
	dctx, cancel := dbconn.Bound(ctx)
	defer cancel()
	if n, err := o.queries.DeleteDeadOutboxBefore(dctx, time.Now().Add(-deadRetention)); err != nil {
		slog.ErrorContext(ctx, "outbox: cleanup of dead events failed", "err", err)
	} else if n > 0 {
		slog.InfoContext(ctx, "outbox: dead events deleted, nobody ran them again in time", "count", n, "older_than", deadRetention.String())
	}
}

// DrainPending claims and dispatches every due row once, returning only after the handlers have run - the run-once seam the e2e suite drives between act and assert, where Run's poll timer would make ordering a race Returns how many rows were dispatched, so a caller can loop to quiescence when a handler's own side effects enqueue further rows
func (o *Outbox) DrainPending(ctx context.Context) int {
	var wg sync.WaitGroup
	defer wg.Wait()
	sem := make(chan struct{}, dispatchWorkers)
	return o.drainDue(ctx, &wg, sem)
}

// Claims batches until the due set is empty, so a burst doesn't wait pollInterval per batch
func (o *Outbox) drainDue(ctx context.Context, wg *sync.WaitGroup, sem chan struct{}) int {
	dispatched := 0
	for ctx.Err() == nil {
		rows, err := o.claim(ctx)
		safego.Beat(ctx) // each claim: between two of them the relay may be waiting on dispatch workers a webhook's retries hold
		if err != nil {
			slog.ErrorContext(ctx, "outbox: claim failed", "err", err)
			return dispatched
		}
		for _, row := range rows {
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return dispatched
			}
			wg.Add(1)
			dispatched++
			scoped := rowScope(ctx, row)
			go func(row db.EventOutbox) {
				defer wg.Done()
				defer func() { <-sem }()
				// handler panics are recovered by the bus - this covers dispatchRow's own decode and
				// bookkeeping; the claim lease expires and the row redelivers
				defer safego.Recover(scoped, "outbox: dispatch of a row")
				o.dispatchRow(scoped, row)
			}(row)
		}
		if len(rows) < claimBatchSize {
			return dispatched
		}
	}
	return dispatched
}

// The claim runs on a bounded context: the loop's own has no deadline, and a claim waiting on a lock would stop every event behind it until the lock is let go
func (o *Outbox) claim(ctx context.Context) ([]db.EventOutbox, error) {
	ctx, cancel := dbconn.Bound(ctx)
	defer cancel()
	return o.queries.ClaimDueOutboxEvents(ctx, db.ClaimDueOutboxEventsParams{
		BatchSize:    claimBatchSize,
		LeaseSeconds: leaseSeconds,
	})
}

// Undecodable rows retry via lease expiry until maxAttempts and then die; a failed delivered-mark just leaves the row to be re-claimed, which is the at-least-once part
func (o *Outbox) dispatchRow(ctx context.Context, row db.EventOutbox) {
	e, ok := o.newEvent(row.EventType)
	undecodable := "no decoder is registered for the event type"
	if ok {
		if err := json.Unmarshal(row.Payload, e); err != nil {
			slog.ErrorContext(ctx, "outbox: event not decoded", "err", err)
			ok, undecodable = false, "the payload could not be decoded: "+err.Error()
		}
	} else {
		slog.ErrorContext(ctx, "outbox: no decoder registered for the event")
	}
	if !ok {
		// Let the lease expire for a natural retry - a plugin re-registering its type fixes it - then give up after maxAttempts so it can't poison the queue forever
		if row.Attempts >= maxAttempts {
			o.killRow(ctx, row, undecodable)
		}
		return
	}

	// Delivered now means "every subscriber succeeded" - a handler error (or panic, converted inside the bus) leaves the row for the lease to replay, which is the retry every compensating handler assumes: without it a failed gift-card restore or stock release is a log line and permanently wrong state - created_at rides along so a redelivery carries the same event time and time-derived dedupe keys stay stable
	if err := o.bus.DispatchAsyncNow(events.WithOutboxID(events.WithEmittedAt(ctx, row.CreatedAt), row.ID), e); err != nil {
		if row.Attempts >= maxAttempts {
			// side effects for a committed event are being abandoned - say so where an operator looks
			o.killRow(ctx, row, "subscribers kept failing: "+err.Error())
			return
		}
		delay := retryDelay(row.Attempts)
		slog.ErrorContext(ctx, "outbox: subscriber failed, the event is replayed", "max_attempts", maxAttempts, "retry_in", delay, "err", err)
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if rerr := o.queries.RescheduleOutboxEvent(rctx, db.RescheduleOutboxEventParams{
			ID: row.ID, DelaySeconds: int32(delay / time.Second), LastError: storedError(err.Error()),
		}); rerr != nil {
			slog.ErrorContext(ctx, "outbox: row not rescheduled, it replays after its lease", "err", rerr)
		}
		return
	}

	// Fresh context because ctx may have been cancelled while the handlers ran - an unmarked-but-dispatched row would replay on restart, and replays are legal but pointless when we can still record completion
	mctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := o.queries.MarkOutboxDelivered(mctx, row.ID); err != nil {
		slog.ErrorContext(ctx, "outbox: row not marked delivered, it replays after its lease", "err", err)
	}
}

// rowScope says what the row is - the event, the row, the attempt - on every line written while it is dispatched: the relay's, and each subscriber's.
// The lines go under the id of the request that wrote the event; an event no request was behind gets a run id of its own instead
func rowScope(ctx context.Context, row db.EventOutbox) context.Context {
	if row.RequestID.Valid && row.RequestID.String != "" {
		ctx = applog.WithRequestID(ctx, row.RequestID.String)
	} else {
		ctx = applog.NewRun(ctx, "outbox")
	}
	return applog.With(ctx, "event_type", row.EventType, "outbox_row", row.ID, "attempt", row.Attempts)
}

// requestIDOf is the id of the request ctx is serving as the column stores it: NULL when no request is behind the work
func requestIDOf(ctx context.Context) sql.NullString {
	id := applog.RequestID(ctx)
	return sql.NullString{String: id, Valid: id != ""}
}

// killRow gives a row up after maxAttempts. It is kept as dead with its last error - not marked delivered, which it was not - where the relay no
// longer claims it and an operator can read it and run it again. One Error record and the alert say so, under the request that wrote the event
func (o *Outbox) killRow(ctx context.Context, row db.EventOutbox, reason string) {
	slog.ErrorContext(ctx, "outbox: event is dead after its last attempt", "reason", reason)
	// The relay's context may already be cancelled - the death still has to be told and recorded
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if o.deadAlert != nil {
		o.deadAlert(ctx, row.EventType, row.ID, reason)
	}
	if err := o.queries.MarkOutboxDead(ctx, db.MarkOutboxDeadParams{ID: row.ID, LastError: storedError(reason)}); err != nil {
		slog.ErrorContext(ctx, "outbox: row not marked dead, it is claimed again after its lease", "err", err)
	}
}

// storedError is an error's text as the row keeps it: cut at maxStoredError bytes, on a rune boundary, so a long one neither fills the row nor ends mid-character
func storedError(text string) sql.NullString {
	if len(text) > maxStoredError {
		text = text[:maxStoredError]
		for !utf8.ValidString(text) {
			text = text[:len(text)-1]
		}
	}
	return sql.NullString{String: text, Valid: text != ""}
}
