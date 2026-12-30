package commands

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/audit"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/outbox"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

type outboxRig struct {
	conn  *sql.DB
	box   *outbox.Outbox
	trail *audit.Service
}

func newOutboxRig(t *testing.T) outboxRig {
	t.Helper()
	conn := testdb.Require(t)
	for _, table := range []string{"event_outbox", "audit_log"} {
		if _, err := conn.Exec(`DELETE FROM ` + table); err != nil {
			t.Fatal(err)
		}
	}
	q := db.New(conn)
	return outboxRig{conn: conn, box: outbox.New(q, nil), trail: audit.NewService(q)}
}

func (r outboxRig) dead(t *testing.T, eventType, said string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := r.conn.QueryRow(`INSERT INTO event_outbox (event_type, payload, attempts, dead_at, last_error, request_id)
		VALUES ($1, '{"secret":"the payload"}'::jsonb, 10, NOW(), $2, 'req-42') RETURNING id`, eventType, said).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// One row of the audit log, the latest: who, what, how it went, and the detail
func (r outboxRig) lastAudit(t *testing.T) (who, action string, success bool, detail map[string]any, rows int) {
	t.Helper()
	if err := r.conn.QueryRow(`SELECT count(*) FROM audit_log`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows == 0 {
		return
	}
	var raw []byte
	if err := r.conn.QueryRow(`SELECT admin_email, action, success, detail FROM audit_log ORDER BY created_at DESC LIMIT 1`).Scan(&who, &action, &success, &raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &detail); err != nil {
		t.Fatalf("audit detail %s: %v", raw, err)
	}
	return
}

func TestOutboxDeadListsWhatAnOperatorNeedsAndNeverThePayload(t *testing.T) {
	r := newOutboxRig(t)
	var out bytes.Buffer
	if err := outboxDead(context.Background(), &out, r.box, 0); err != nil || strings.TrimSpace(out.String()) != "no dead events" {
		t.Fatalf("with nothing dead: %q, %v", out.String(), err)
	}

	id := r.dead(t, "order.placed", "subscribers kept failing: smtp: 451 try again later\nsecond line of the driver's output")
	out.Reset()
	if err := outboxDead(context.Background(), &out, r.box, 0); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "ID") {
		t.Fatalf("want a header and one row, got:\n%s", out.String())
	}
	row := lines[1]
	for _, want := range []string{id.String(), "order.placed", "10", "req-42", "subscribers kept failing: smtp: 451 try again later second line of the driver's output"} {
		if !strings.Contains(row, want) {
			t.Errorf("the row does not show %q:\n%s", want, row)
		}
	}
	if strings.Contains(out.String(), "the payload") {
		t.Errorf("the payload was printed:\n%s", out.String())
	}
}

func TestOutboxRetryQueuesTheEventAgainAndWritesWhoDidIt(t *testing.T) {
	r := newOutboxRig(t)
	id := r.dead(t, "order.placed", "subscribers kept failing: smtp down")
	var out bytes.Buffer

	if err := outboxRetry(context.Background(), &out, r.box, r.trail, id.String()); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), id.String()) || !strings.Contains(out.String(), "queued again") {
		t.Errorf("printed %q", out.String())
	}
	var attempts int
	var deadAt sql.NullTime
	if err := r.conn.QueryRow(`SELECT attempts, dead_at FROM event_outbox WHERE id = $1`, id).Scan(&attempts, &deadAt); err != nil {
		t.Fatal(err)
	}
	if deadAt.Valid || attempts != 0 {
		t.Errorf("the row is dead = %v with %d attempts, want it live with none", deadAt.Valid, attempts)
	}
	who, action, success, detail, rows := r.lastAudit(t)
	if rows != 1 || who != "cli" || action != "retryDeadOutboxEvent" || !success || detail["id"] != id.String() || detail["event_type"] != "order.placed" || detail["via"] != "cli" {
		t.Errorf("audit: %d rows, the last by %q: %s success=%v %v - want one row saying the CLI queued this event again", rows, who, action, success, detail)
	}
}

// A requeue that is refused is still somebody at a terminal trying to run an event again: it is refused by its code, and it is on the trail as a failure
func TestOutboxRetryRefusesWhatIsNotDeadAndSaysSoOnTheTrail(t *testing.T) {
	r := newOutboxRig(t)
	var live uuid.UUID
	if err := r.conn.QueryRow(`INSERT INTO event_outbox (event_type, payload, next_attempt_at) VALUES ('order.placed', '{}'::jsonb, NOW() + interval '1 hour') RETURNING id`).Scan(&live); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer

	err := outboxRetry(context.Background(), &out, r.box, r.trail, live.String())
	if !errors.Is(err, outbox.ErrEventNotDead) || apperr.ClassOf(err) != apperr.ClassConflict {
		t.Fatalf("a live event: %v (%s), want OUTBOX_EVENT_NOT_DEAD", err, apperr.ClassOf(err))
	}
	if _, _, success, detail, rows := r.lastAudit(t); rows != 1 || success || detail["id"] != live.String() {
		t.Errorf("audit: %d rows, success = %v, %v - want the refused attempt recorded as a failure", rows, success, detail)
	}

	err = outboxRetry(context.Background(), &out, r.box, r.trail, uuid.NewString())
	if !errors.Is(err, outbox.ErrEventNotFound) || apperr.ClassOf(err) != apperr.ClassNotFound {
		t.Fatalf("no such event: %v (%s), want OUTBOX_EVENT_NOT_FOUND", err, apperr.ClassOf(err))
	}

	err = outboxRetry(context.Background(), &out, r.box, r.trail, "the-third-one")
	if apperr.ClassOf(err) != apperr.ClassValidation {
		t.Fatalf("an id that is not one: %v (%s), want a validation refusal", err, apperr.ClassOf(err))
	}
	if _, _, _, _, rows := r.lastAudit(t); rows != 2 {
		t.Errorf("%d audit rows, want two: an id that names no event is a typo, not an attempt on one", rows)
	}
	if out.Len() != 0 {
		t.Errorf("a refused requeue printed %q", out.String())
	}
}
