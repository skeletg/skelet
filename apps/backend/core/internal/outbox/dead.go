package outbox

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// What Requeue refuses with. A row still being delivered is the relay's and a delivered one is done: neither is anybody's to run again
var (
	ErrEventNotDead  = apperr.New("OUTBOX_EVENT_NOT_DEAD", apperr.ClassConflict, "this event is not dead: it is still being delivered, or it already was")
	ErrEventNotFound = apperr.New("OUTBOX_EVENT_NOT_FOUND", apperr.ClassNotFound, "no such outbox event")
)

const (
	defaultDeadList = 100
	maxDeadList     = 500
)

// A DeadEvent is an event that ran out of attempts, as an operator reads it: what it was, when it was written and given up on, and what was last said
// of it. Its payload is not here, and is not read by the query behind this: it holds what the event was about, which the reason for its failure does not need
type DeadEvent struct {
	ID        uuid.UUID
	EventType string
	Attempts  int
	CreatedAt time.Time
	DiedAt    time.Time
	LastError string
	RequestID string // the request that wrote the event, "" when none did
}

// ListDead returns the dead events, the most recently dead first. A limit of 0 or less is the default 100; the most one call returns is 500
func (o *Outbox) ListDead(ctx context.Context, limit int) ([]DeadEvent, error) {
	if limit <= 0 {
		limit = defaultDeadList
	}
	rows, err := o.queries.ListDeadOutboxEvents(ctx, int32(min(limit, maxDeadList)))
	if err != nil {
		return nil, apperr.Internal("the dead events could not be listed").Because(err)
	}
	out := make([]DeadEvent, len(rows))
	for i, r := range rows {
		out[i] = DeadEvent{
			ID: r.ID, EventType: r.EventType, Attempts: int(r.Attempts), CreatedAt: r.CreatedAt,
			DiedAt: r.DeadAt.Time, LastError: r.LastError.String, RequestID: r.RequestID.String,
		}
	}
	return out, nil
}

// Requeue puts a dead event back in the queue with its attempts reset, due now, and answers its type. The relay claims it on its next pass and
// dispatches it as it does any replay: subscribers see the same row id, so one that already handled it recognises it.
// ErrEventNotDead for a row that is not dead, ErrEventNotFound for one that is not there
func (o *Outbox) Requeue(ctx context.Context, id uuid.UUID) (eventType string, err error) {
	eventType, err = o.queries.RequeueDeadOutboxEvent(ctx, id)
	if err == nil {
		return eventType, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", apperr.Internal("the event could not be queued again").Because(err)
	}
	// Nothing was dead under that id: say whether the row is there at all
	if _, err := o.queries.GetOutboxEventState(ctx, id); errors.Is(err, sql.ErrNoRows) {
		return "", ErrEventNotFound
	} else if err != nil {
		return "", apperr.Internal("the event could not be read").Because(err)
	}
	return "", ErrEventNotDead
}

// A Backlog is what the relay owes at one moment, for the health panel
type Backlog struct {
	Dead int // events that ran out of attempts and are kept
	// Events that are due and that no claim is holding. One being dispatched, and one waiting out a retry's backoff, is not counted: the relay has it in hand
	Due int
	// How far past due the oldest of those is. A relay that is running claims a due row within its poll, so minutes here mean nothing is draining
	OldestLate time.Duration
}

// Backlog reads what the relay owes right now
func (o *Outbox) Backlog(ctx context.Context) (Backlog, error) {
	row, err := o.queries.OutboxBacklog(ctx)
	if err != nil {
		return Backlog{}, apperr.Internal("the outbox backlog could not be read").Because(err)
	}
	return Backlog{Dead: int(row.Dead), Due: int(row.Due), OldestLate: time.Duration(row.OldestLateSeconds * float64(time.Second))}, nil
}
