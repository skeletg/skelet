package outbox

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A row of the relay's own kind, already dead: how long ago, after how many attempts, saying what
func (r *relay) insertDead(t *testing.T, ago time.Duration, said string) uuid.UUID {
	t.Helper()
	id := r.insertRaw(t, r.kind, `{"kind":"`+r.kind+`","note":"owed"}`, maxAttempts)
	if _, err := r.conn.Exec(`UPDATE event_outbox SET dead_at = NOW() - make_interval(secs => $1), last_error = $2, request_id = 'req-1' WHERE id = $3`,
		ago.Seconds(), said, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (r *relay) deadOfKind(t *testing.T, limit int) []DeadEvent {
	t.Helper()
	all, err := r.ListDead(context.Background(), limit)
	if err != nil {
		t.Fatal(err)
	}
	var mine []DeadEvent
	for _, e := range all {
		if e.EventType == r.kind {
			mine = append(mine, e)
		}
	}
	return mine
}

func TestTheDeadEventsAreListedMostRecentFirstWithWhatAnOperatorReads(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	older := r.insertDead(t, 2*time.Hour, "subscribers kept failing: smtp down")
	newer := r.insertDead(t, time.Minute, "no decoder is registered for the event type")
	r.insertRaw(t, r.kind, `{}`, 3) // still being delivered: not on the list

	got := r.deadOfKind(t, 0)
	if len(got) != 2 || got[0].ID != newer || got[1].ID != older {
		t.Fatalf("listed %+v, want the two dead rows, the one that died a minute ago first", got)
	}
	e := got[1]
	if e.EventType != r.kind || e.Attempts != maxAttempts || e.LastError != "subscribers kept failing: smtp down" || e.RequestID != "req-1" ||
		e.CreatedAt.IsZero() || time.Since(e.DiedAt) < time.Hour || time.Since(e.DiedAt) > 3*time.Hour {
		t.Errorf("the row does not say what it was, when it died, after how many attempts, of what and for which request: %+v", e)
	}
}

func TestTheDeadListIsCappedAndDefaultsToAHundred(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	for range 3 {
		r.insertDead(t, time.Minute, "x")
	}
	all, err := r.ListDead(context.Background(), 2)
	if err != nil || len(all) != 2 {
		t.Fatalf("a limit of 2 returned %d rows, %v", len(all), err)
	}
	if all, err = r.ListDead(context.Background(), -5); err != nil || len(all) < 3 {
		t.Fatalf("no limit returned %d rows, %v: want the default, which holds all three", len(all), err)
	}
}

// Run again: the row goes back to the queue with its attempts reset, the relay claims it on its next pass, and its subscribers get the same event
// under the same row id - which is how one that already handled it would know
func TestADeadEventQueuedAgainIsDeliveredOnTheNextPass(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	id := r.insertDead(t, time.Hour, "subscribers kept failing: smtp down")

	eventType, err := r.Requeue(context.Background(), id)
	if err != nil || eventType != r.kind {
		t.Fatalf("Requeue = %q, %v", eventType, err)
	}
	attempts, delivered := r.rowState(t, id)
	if dead, said := r.rowDeath(t, id); dead || delivered || attempts != 0 || said == "" {
		t.Fatalf("after the requeue: dead = %v, delivered = %v, attempts = %d, last_error = %q - want a live row with no attempts that still says what it died of",
			dead, delivered, attempts, said)
	}
	if len(r.deadOfKind(t, 0)) != 0 {
		t.Error("the requeued row is still on the dead list")
	}

	r.DrainPending(context.Background())

	got := r.delivered()
	if len(got) != 1 || got[0].Note != "owed" {
		t.Fatalf("the subscriber got %+v, want the one event that was owed", got)
	}
	r.mu.Lock()
	rowID := r.ids[0]
	r.mu.Unlock()
	if rowID != id {
		t.Errorf("the subscriber was handed row %s, want %s: the same event, not a new one", rowID, id)
	}
	if attempts, delivered := r.rowState(t, id); !delivered || attempts != 1 {
		t.Errorf("delivered = %v after %d attempts, want delivered on the first", delivered, attempts)
	}
}

// Only a dead event can be run again. One the relay is still delivering is the relay's, one that was delivered is done, and one that is not there is not there
func TestOnlyADeadEventCanBeQueuedAgain(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	retrying := r.insertRaw(t, r.kind, `{}`, 4)
	if _, err := conn.Exec(`UPDATE event_outbox SET next_attempt_at = NOW() + interval '1 hour', last_error = 'smtp down' WHERE id = $1`, retrying); err != nil {
		t.Fatal(err)
	}
	done := r.insertRaw(t, r.kind, `{}`, 1)
	if _, err := conn.Exec(`UPDATE event_outbox SET delivered_at = NOW() WHERE id = $1`, done); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		id    uuid.UUID
		want  error
		code  string
		class apperr.Class
	}{
		"still retrying": {retrying, ErrEventNotDead, "OUTBOX_EVENT_NOT_DEAD", apperr.ClassConflict},
		"delivered":      {done, ErrEventNotDead, "OUTBOX_EVENT_NOT_DEAD", apperr.ClassConflict},
		"no such event":  {uuid.New(), ErrEventNotFound, "OUTBOX_EVENT_NOT_FOUND", apperr.ClassNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := r.Requeue(context.Background(), tc.id)
			if !errors.Is(err, tc.want) || apperr.CodeOf(err) != tc.code || apperr.ClassOf(err) != tc.class {
				t.Fatalf("Requeue = %v (%s %s), want %s %s", err, apperr.ClassOf(err), apperr.CodeOf(err), tc.class, tc.code)
			}
		})
	}
	if attempts, delivered := r.rowState(t, retrying); attempts != 4 || delivered {
		t.Errorf("the refused requeue touched the row it refused: attempts = %d, delivered = %v", attempts, delivered)
	}
}
