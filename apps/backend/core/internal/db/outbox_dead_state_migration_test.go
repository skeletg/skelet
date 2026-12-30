package db

import (
	"database/sql"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/migfile"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// Rolled back, a dead row must not be claimed again by a relay that knows nothing of dead rows: it goes back to what such a row was before, delivered.
// A row that was still retrying stays owed. Rolled forward again, the columns are there and empty
func TestTheDeadStateMigrationRollsBackToDeliveredRows(t *testing.T) {
	conn := testdb.Require(t)
	tx, err := conn.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	mig, err := migfile.Read("migrations/20261230191502_outbox_dead_state.sql")
	if err != nil {
		t.Fatal(err)
	}
	insert := func(extra string) (id string) {
		t.Helper()
		if err := tx.QueryRowContext(t.Context(),
			`INSERT INTO event_outbox (event_type, payload, attempts) VALUES ('migration.probe', '{}'::jsonb, 3) RETURNING id`).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if extra != "" {
			if _, err := tx.ExecContext(t.Context(), `UPDATE event_outbox SET `+extra+` WHERE id = $1`, id); err != nil {
				t.Fatal(err)
			}
		}
		return id
	}
	dead := insert(`dead_at = NOW() - interval '3 days', last_error = 'subscribers kept failing: smtp down'`)
	retrying := insert(`last_error = 'smtp down'`)

	if _, err = tx.ExecContext(t.Context(), mig.Down()); err != nil {
		t.Fatalf("down: %v", err)
	}
	delivered := func(id string) bool {
		t.Helper()
		var at sql.NullTime
		if err := tx.QueryRowContext(t.Context(), `SELECT delivered_at FROM event_outbox WHERE id = $1`, id).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at.Valid
	}
	if !delivered(dead) {
		t.Error("rolled back, the dead row is undelivered: the older relay would claim it and run its subscribers again")
	}
	if delivered(retrying) {
		t.Error("rolled back, a row that was still retrying reads as delivered: its event would never run")
	}

	if _, err = tx.ExecContext(t.Context(), mig.Up()); err != nil {
		t.Fatalf("up again: %v", err)
	}
	var deadAt sql.NullTime
	var said sql.NullString
	if err := tx.QueryRowContext(t.Context(), `SELECT dead_at, last_error FROM event_outbox WHERE id = $1`, dead).Scan(&deadAt, &said); err != nil {
		t.Fatal(err)
	}
	if deadAt.Valid || said.Valid {
		t.Errorf("up again, the row came back dead (%v) saying %q: nothing tells a formerly dead row from a delivered one", deadAt.Valid, said.String)
	}
}
