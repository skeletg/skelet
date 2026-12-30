package dbconn_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// A pool of one connection, opened the way every process opens its own, so a test can tell whether that one connection came back
func onePool(t *testing.T) *sql.DB {
	t.Helper()
	dsn, reason := testdb.URL("DATABASE_URL")
	if dsn == "" {
		t.Skip(reason)
	}
	conn, err := dbconn.Connect(dsn, dbconn.WithMaxConns(1))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func backendPID(t *testing.T, conn *sql.DB) int {
	t.Helper()
	var pid int
	if err := conn.QueryRowContext(context.Background(), "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatalf("backend pid: %v", err)
	}
	return pid
}

// stillRunning counts the server's sessions that are running a statement carrying marker, seen from a second pool so the one under test is not asked
func stillRunning(t *testing.T, marker string) int {
	t.Helper()
	return sessions(t, testdb.Require(t), "state = 'active'", marker)
}

func sessions(t *testing.T, watch *sql.DB, where, marker string) int {
	t.Helper()
	var n int
	err := watch.QueryRowContext(context.Background(),
		"SELECT count(*) FROM pg_stat_activity WHERE "+where+" AND pid <> pg_backend_pid() AND query LIKE '%' || $1 || '%'", marker).Scan(&n)
	if err != nil {
		t.Fatalf("pg_stat_activity: %v", err)
	}
	return n
}

// The request is stopped, and so is what it was waiting on: the server stops the statement, and the connection goes back to the pool whole
func TestAStatementIsStoppedOnTheServerWhenItsContextEnds(t *testing.T) {
	conn := onePool(t)
	before := backendPID(t, conn)
	marker := "cancel-probe-" + uuid.NewString()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := conn.ExecContext(ctx, fmt.Sprintf("/* %s */ SELECT pg_sleep(30)", marker))
	took := time.Since(started)

	if err == nil {
		t.Fatal("a statement that slept past its context did not fail")
	}
	if took > 2*time.Second {
		t.Errorf("returned after %v, want within two seconds of a 200ms deadline", took)
	}
	if v := apperr.Resolve(ctx, err); v.Code != apperr.CodeTimeout {
		t.Errorf("the error resolves to %q (%v), want TIMEOUT", v.Code, err)
	}
	if n := stillRunning(t, marker); n != 0 {
		t.Errorf("%d session is still running the statement on the server", n)
	}
	if after := backendPID(t, conn); after != before {
		t.Errorf("the connection was given up: backend %d before, %d after", before, after)
	}
}

// A caller who leaves stops its statement the same way
func TestAStatementIsStoppedWhenItsCallerLeaves(t *testing.T) {
	conn := onePool(t)
	before := backendPID(t, conn)
	marker := "cancel-probe-" + uuid.NewString()

	ctx, leave := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, leave)
	started := time.Now()
	_, err := conn.ExecContext(ctx, fmt.Sprintf("/* %s */ SELECT pg_sleep(30)", marker))
	if err == nil {
		t.Fatal("the statement outlived its caller")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("returned after %v", took)
	}
	if v := apperr.Resolve(ctx, err); !v.Abandoned {
		t.Errorf("the error resolves to %q (%v), want an abandoned request", v.Code, err)
	}
	if n := stillRunning(t, marker); n != 0 {
		t.Errorf("%d session is still running the statement on the server", n)
	}
	if after := backendPID(t, conn); after != before {
		t.Errorf("the connection was given up: backend %d before, %d after", before, after)
	}
}

// A mutation its deadline stops inside a transaction writes nothing, holds nothing on the server, and the pool serves the next request.
// The statement is stopped as above. The transaction's own connection is not reused: database/sql rolls back on the context that has ended, the driver cannot send that, and so it closes
// the connection - which is what makes the server abort the transaction. The pool opens another when it is next asked
func TestATransactionCutByItsDeadlineLeavesNoRow(t *testing.T) {
	conn := onePool(t)
	watch := testdb.Require(t)
	bg := context.Background()
	table := "dbconn_cut_" + uuid.NewString()[:8]
	marker := "cut-probe-" + uuid.NewString()
	if _, err := conn.ExecContext(bg, fmt.Sprintf(`CREATE TABLE %q (n int)`, table)); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _, _ = conn.ExecContext(bg, fmt.Sprintf(`DROP TABLE IF EXISTS %q`, table)) })

	ctx, cancel := context.WithTimeout(bg, 300*time.Millisecond)
	defer cancel()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`INSERT INTO %q (n) VALUES (1)`, table)); err != nil {
		t.Fatalf("insert: %v", err)
	}
	started := time.Now()
	_, err = tx.ExecContext(ctx, fmt.Sprintf("/* %s */ SELECT pg_sleep(30)", marker))
	if err == nil {
		t.Fatal("the statement that slept past the deadline did not fail")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("returned after %v", took)
	}
	if v := apperr.Resolve(ctx, err); v.Code != apperr.CodeTimeout {
		t.Errorf("the error resolves to %q (%v), want TIMEOUT", v.Code, err)
	}
	if err := tx.Commit(); err == nil {
		t.Error("a transaction whose deadline passed was committed")
	} else if !errors.Is(err, sql.ErrTxDone) && !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("commit refused with %v, want the transaction already ended", err)
	}

	// The server ends the session as soon as it reads the closed socket, which is not the same instant the driver closed it
	held := 1
	for wait := time.Now().Add(2 * time.Second); held != 0 && time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
		held = sessions(t, watch, "state <> 'idle'", marker)
	}
	if held != 0 {
		t.Errorf("%d session still holds the transaction on the server", held)
	}

	var rows int
	if err := conn.QueryRowContext(bg, fmt.Sprintf(`SELECT count(*) FROM %q`, table)).Scan(&rows); err != nil {
		t.Fatalf("the pool did not serve the next request: %v", err)
	}
	if rows != 0 {
		t.Errorf("%d row was left by a transaction its deadline cut", rows)
	}
}

// A statement that finishes in time is untouched by any of it
func TestAStatementInsideItsDeadlineIsNotCancelled(t *testing.T) {
	conn := onePool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for range 20 {
		var one int
		if err := conn.QueryRowContext(ctx, "SELECT 1 FROM pg_sleep(0.01)").Scan(&one); err != nil || one != 1 {
			t.Fatalf("a statement inside its deadline failed: %v", err)
		}
	}
}
