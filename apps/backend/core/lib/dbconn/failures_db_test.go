package dbconn_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// A pool of its own, opened the way the server opens one, against the test database
func tracedPool(t *testing.T, inner pgx.QueryTracer) *sql.DB {
	t.Helper()
	dsn, reason := testdb.URL("DATABASE_URL")
	if dsn == "" {
		t.Skip(reason)
	}
	conn, err := dbconn.Connect(dsn, dbconn.WithQueryTracer(dbconn.FailureTracer(inner)), dbconn.WithMaxConns(2))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func TestAFailedQueryLeavesItsNameAndTheLineThatIssuedIt(t *testing.T) {
	conn := tracedPool(t, nil)
	ctx := applog.WithRequestID(context.Background(), "rid-db")

	_, err := conn.ExecContext(ctx, "-- name: TouchMissingTable :exec\nUPDATE dbconn_no_such_table SET x = 1")
	if err == nil {
		t.Fatal("the query against a missing table did not fail")
	}
	fault, ok := applog.FaultFor(ctx, err)
	if !ok {
		t.Fatalf("nothing was recorded for %v", err)
	}
	if fault.Query != "TouchMissingTable" {
		t.Errorf("query = %q, want the sqlc name from the statement's header", fault.Query)
	}
	if !strings.HasPrefix(fault.Origin, "dbconn/failures_db_test.go:") {
		t.Errorf("origin = %q, want the line in this file that issued the query", fault.Origin)
	}

	// Rows that fail while they are read are a failed query too
	err = readAll(ctx, conn, "-- name: DivideWhileReading :many\nSELECT 1 / (2 - g) FROM generate_series(1, 3) g")
	if err == nil {
		t.Fatal("dividing by zero while reading did not fail")
	}
	if fault, ok := applog.FaultFor(ctx, err); !ok || fault.Query != "DivideWhileReading" {
		t.Errorf("a failure while reading rows recorded %+v, %v", fault, ok)
	}
}

func readAll(ctx context.Context, conn *sql.DB, query string) error {
	rows, err := conn.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
	}
	return rows.Err()
}

var errNameTaken = errors.New("that name is taken")

// What a repository does with a unique violation: answer with its own sentinel. The violation is recorded, and the sentinel - which is what the boundary is handed - has nothing pinned on it
func TestAHandledUniqueViolationAttachesToNothing(t *testing.T) {
	conn := tracedPool(t, nil)
	ctx := applog.WithRequestID(context.Background(), "rid-db")
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE dbconn_names (name text PRIMARY KEY) ON COMMIT DROP"); err != nil {
		t.Fatal(err)
	}
	insert := func() error {
		_, err := tx.ExecContext(ctx, "-- name: InsertName :exec\nINSERT INTO dbconn_names (name) VALUES ('same')")
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return errNameTaken
		}
		return err
	}
	if err := insert(); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	err = insert()
	if !errors.Is(err, errNameTaken) {
		t.Fatalf("second insert = %v, want the sentinel", err)
	}
	if fault, ok := applog.FaultFor(ctx, err); ok {
		t.Errorf("the sentinel was given the violation's fault: %+v", fault)
	}
}

func TestAQueryThatSucceedsOrFindsNothingRecordsNothing(t *testing.T) {
	conn := tracedPool(t, nil)
	ctx := applog.WithRequestID(context.Background(), "rid-db")
	var n int
	err := conn.QueryRowContext(ctx, "SELECT 1 WHERE false").Scan(&n)
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("err = %v, want sql.ErrNoRows", err)
	}
	if _, ok := applog.FaultFor(ctx, err); ok {
		t.Error("a no-rows miss was recorded as a failed query")
	}
	if err := conn.QueryRowContext(ctx, "SELECT 1").Scan(&n); err != nil {
		t.Fatal(err)
	}
}

type spyTracer struct{ starts, ends, prepares int }

func (s *spyTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	s.starts++
	return ctx
}
func (s *spyTracer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) { s.ends++ }
func (s *spyTracer) TracePrepareStart(ctx context.Context, _ *pgx.Conn, _ pgx.TracePrepareStartData) context.Context {
	s.prepares++
	return ctx
}
func (s *spyTracer) TracePrepareEnd(context.Context, *pgx.Conn, pgx.TracePrepareEndData) {}

// The wrapper must not switch the tracer underneath it off - the OTel spans ride on the same hooks
func TestTheTracerUnderneathStillSeesEveryHook(t *testing.T) {
	spy := &spyTracer{}
	conn := tracedPool(t, spy)
	ctx := context.Background()
	var n int
	if err := conn.QueryRowContext(ctx, "SELECT 41 + 1").Scan(&n); err != nil || n != 42 {
		t.Fatalf("query through the wrapped tracer = %d, %v", n, err)
	}
	if spy.starts == 0 || spy.starts != spy.ends {
		t.Errorf("the inner tracer saw %d starts and %d ends", spy.starts, spy.ends)
	}
	stmt, err := conn.PrepareContext(ctx, "SELECT $1::int")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stmt.Close() }()
	if spy.prepares == 0 {
		t.Error("the inner tracer's prepare hook was not passed on")
	}
}
