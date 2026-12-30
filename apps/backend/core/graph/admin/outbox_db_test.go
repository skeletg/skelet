package admin

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"

	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/outbox"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

type deadEventsFixture struct {
	escalationFixture
	conn    *sql.DB
	manager context.Context // holds scheduler.manage
	viewer  context.Context // holds scheduler.view, which reads the jobs and nothing here
}

func newDeadEventsFixture(t *testing.T) deadEventsFixture {
	t.Helper()
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	if _, err := conn.Exec(`DELETE FROM event_outbox`); err != nil {
		t.Fatal(err)
	}
	f.r.Outbox = outbox.New(db.New(conn), nil)
	_, manager := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "scheduler.manage"}))
	_, viewer := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "scheduler.view"}))
	return deadEventsFixture{escalationFixture: f, conn: conn, manager: manager, viewer: viewer}
}

func (f deadEventsFixture) query() *queryResolver { return &queryResolver{f.r.Resolver} }

// A row in the state the SET clause puts it in
func (f deadEventsFixture) event(t *testing.T, eventType, set string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := f.conn.QueryRow(`INSERT INTO event_outbox (event_type, payload, attempts) VALUES ($1, '{"card":"the payload"}'::jsonb, 10) RETURNING id`, eventType).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if set != "" {
		if _, err := f.conn.Exec(`UPDATE event_outbox SET `+set+` WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestDeadOutboxEventsListsThemForAnAdminWhoManagesTheScheduler(t *testing.T) {
	f := newDeadEventsFixture(t)
	older := f.event(t, "order.placed", `created_at = NOW() - interval '4 hours', dead_at = NOW() - interval '3 hours', last_error = 'subscribers kept failing: smtp down', request_id = 'req-7'`)
	newer := f.event(t, "customer.registered", `dead_at = NOW() - interval '5 minutes', last_error = 'no decoder is registered for the event type'`)
	f.event(t, "order.placed", `next_attempt_at = NOW() + interval '1 hour'`)
	f.event(t, "order.placed", `delivered_at = NOW()`)

	got, err := f.query().DeadOutboxEvents(f.manager, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != newer.String() || got[1].ID != older.String() {
		t.Fatalf("listed %d events, want the two dead ones, the most recently dead first: %+v", len(got), got)
	}
	e := got[1]
	if e.EventType != "order.placed" || e.Attempts != 10 || e.LastError != "subscribers kept failing: smtp down" ||
		e.RequestID == nil || *e.RequestID != "req-7" || e.CreatedAt.IsZero() || !e.DiedAt.After(e.CreatedAt) {
		t.Errorf("the row does not say what it was, when it died, after how many attempts, of what and for which request: %+v (request %v)", e, e.RequestID)
	}
	if got[0].RequestID != nil {
		t.Errorf("an event no request wrote has request id %q, want null", *got[0].RequestID)
	}

	one := int32(1)
	if got, err = f.query().DeadOutboxEvents(f.manager, &one); err != nil || len(got) != 1 || got[0].ID != newer.String() {
		t.Errorf("limit 1 listed %+v, %v - want the most recently dead alone", got, err)
	}
}

func TestRetryDeadOutboxEventQueuesItAgain(t *testing.T) {
	f := newDeadEventsFixture(t)
	id := f.event(t, "order.placed", `dead_at = NOW() - interval '1 hour', last_error = 'subscribers kept failing: smtp down'`)

	ok, err := f.r.RetryDeadOutboxEvent(f.manager, id.String())
	if err != nil || !ok {
		t.Fatalf("retryDeadOutboxEvent = %v, %v", ok, err)
	}

	var attempts int
	var dead, due bool
	if err := f.conn.QueryRow(`SELECT attempts, dead_at IS NOT NULL, next_attempt_at <= NOW() AND delivered_at IS NULL FROM event_outbox WHERE id = $1`, id).Scan(&attempts, &dead, &due); err != nil {
		t.Fatal(err)
	}
	if dead || !due || attempts != 0 {
		t.Errorf("after the retry the row is dead = %v, due = %v, attempts = %d - want it live, due now, with its attempts reset", dead, due, attempts)
	}
	if left, err := f.query().DeadOutboxEvents(f.manager, nil); err != nil || len(left) != 0 {
		t.Errorf("the list still holds %d events, %v", len(left), err)
	}
}

// scheduler.view reads the jobs; the dead events and running one again take scheduler.manage, and so does nothing at all for somebody signed out
func TestDeadOutboxEventsAreForbiddenWithoutSchedulerManage(t *testing.T) {
	f := newDeadEventsFixture(t)
	id := f.event(t, "order.placed", `dead_at = NOW(), last_error = 'x'`)

	for name, ctx := range map[string]context.Context{"an admin with scheduler.view": f.viewer, "nobody": context.Background()} {
		t.Run(name, func(t *testing.T) {
			want := apperr.ClassForbidden
			if ctx == context.Background() {
				want = apperr.ClassAuth
			}
			if got, err := f.query().DeadOutboxEvents(ctx, nil); apperr.ClassOf(err) != want || got != nil {
				t.Errorf("the list answered %v, %v (%s) - want %s and nothing", got, err, apperr.ClassOf(err), want)
			}
			if ok, err := f.r.RetryDeadOutboxEvent(ctx, id.String()); apperr.ClassOf(err) != want || ok {
				t.Errorf("the retry answered %v, %v (%s) - want %s", ok, err, apperr.ClassOf(err), want)
			}
		})
	}
	var dead bool
	if err := f.conn.QueryRow(`SELECT dead_at IS NOT NULL FROM event_outbox WHERE id = $1`, id).Scan(&dead); err != nil || !dead {
		t.Errorf("a refused retry changed the row: dead = %v, %v", dead, err)
	}
}

func TestRetryDeadOutboxEventRefusesWhatIsNotDead(t *testing.T) {
	f := newDeadEventsFixture(t)
	for name, tc := range map[string]struct {
		id    string
		want  error
		code  string
		class apperr.Class
	}{
		"still being delivered": {f.event(t, "order.placed", `next_attempt_at = NOW() + interval '1 hour'`).String(), outbox.ErrEventNotDead, "OUTBOX_EVENT_NOT_DEAD", apperr.ClassConflict},
		"already delivered":     {f.event(t, "order.placed", `delivered_at = NOW()`).String(), outbox.ErrEventNotDead, "OUTBOX_EVENT_NOT_DEAD", apperr.ClassConflict},
		"no such event":         {uuid.NewString(), outbox.ErrEventNotFound, "OUTBOX_EVENT_NOT_FOUND", apperr.ClassNotFound},
		"not an id":             {"the-third-one", nil, "INVALID_ID", apperr.ClassValidation},
	} {
		t.Run(name, func(t *testing.T) {
			ok, err := f.r.RetryDeadOutboxEvent(f.manager, tc.id)
			if ok || apperr.CodeOf(err) != tc.code || apperr.ClassOf(err) != tc.class || (tc.want != nil && !errors.Is(err, tc.want)) {
				t.Errorf("retryDeadOutboxEvent = %v, %v (%s %s) - want %s %s", ok, err, apperr.ClassOf(err), apperr.CodeOf(err), tc.class, tc.code)
			}
		})
	}
}
