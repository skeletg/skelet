package wiring

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/health"
	"github.com/skeletg/skelet/apps/backend/core/internal/outbox"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// The background / outbox check as the panel runs it, over the rows the test put there
func outboxCheck(t *testing.T, conn *sql.DB) health.Result {
	t.Helper()
	r := health.NewRegistry() // a new one each time: a registry remembers its last report for a moment
	registerBackgroundChecks(r, healthDeps{Outbox: outbox.New(db.New(conn), nil)})
	for _, g := range r.Run(context.Background(), time.Now()).Groups {
		if g.Key != "background" {
			continue
		}
		for _, c := range g.Checks {
			if c.Key == "outbox" {
				return c.Result
			}
		}
	}
	t.Fatal("no background / outbox check ran")
	return health.Result{}
}

// What the panel says of the outbox, state by state: nothing owed, a row the relay has in hand, a row a few minutes late, one half an hour late,
// and a dead one - which is BAD however well the queue is draining
func TestTheOutboxCheckSaysWhatIsOwedAndWhatHasDied(t *testing.T) {
	conn := testdb.Require(t)
	reset := func(t *testing.T) {
		t.Helper()
		if _, err := conn.Exec(`DELETE FROM event_outbox`); err != nil {
			t.Fatal(err)
		}
	}
	row := func(t *testing.T, set string) {
		t.Helper()
		var id string
		if err := conn.QueryRow(`INSERT INTO event_outbox (event_type, payload) VALUES ('health.probe', '{}'::jsonb) RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(`UPDATE event_outbox SET `+set+` WHERE id = $1`, id); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM event_outbox WHERE event_type = 'health.probe'`) })

	for name, tc := range map[string]struct {
		rows   []string
		status health.Status
		detail string
		hint   string
	}{
		"nothing in the queue": {nil, health.StatusOK, "nothing overdue", ""},
		"only rows the relay has in hand, or is done with": {[]string{
			`next_attempt_at = NOW() + interval '10 minutes'`,                          // claimed: its lease
			`next_attempt_at = NOW() + interval '2 minutes', last_error = 'smtp down'`, // waiting out a retry
			`delivered_at = NOW(), next_attempt_at = NOW() - interval '1 hour'`,
		}, health.StatusOK, "nothing overdue", ""},
		"a row just due": {[]string{`next_attempt_at = NOW() - interval '20 seconds'`}, health.StatusOK, "1 due, the oldest 20s late", ""},
		"minutes late": {[]string{
			`next_attempt_at = NOW() - interval '6 minutes'`, `next_attempt_at = NOW() - interval '1 minute'`,
		}, health.StatusWarn, "2 due, the oldest 6m late", "past their time"},
		"half an hour late": {[]string{`next_attempt_at = NOW() - interval '31 minutes'`}, health.StatusBad, "1 due, the oldest 31m late", "relay may not be running"},
		"one dead, the queue draining": {[]string{
			`dead_at = NOW() - interval '2 days', last_error = 'subscribers kept failing: smtp down', next_attempt_at = NOW() - interval '2 days'`,
		}, health.StatusBad, "1 dead, nothing overdue", "listed below"},
		"dead and stuck": {[]string{
			`dead_at = NOW(), last_error = 'x'`, `dead_at = NOW(), last_error = 'y'`, `next_attempt_at = NOW() - interval '45 minutes'`,
		}, health.StatusBad, "2 dead, 1 due, the oldest 45m late", "relay may not be running"},
	} {
		t.Run(name, func(t *testing.T) {
			reset(t)
			for _, set := range tc.rows {
				row(t, set)
			}
			got := outboxCheck(t, conn)
			if got.Status != tc.status || got.Detail != tc.detail || !strings.Contains(got.Hint, tc.hint) || (tc.hint == "") != (got.Hint == "") {
				t.Errorf("the check reads %s %q, hint %q - want %s %q, hint about %q", got.Status, got.Detail, got.Hint, tc.status, tc.detail, tc.hint)
			}
		})
	}
}
