package dbconn_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

func isDatabaseOutage(t *testing.T, name string, v apperr.Verdict) {
	t.Helper()
	if v.Code != "DATABASE_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepDatabase {
		t.Fatalf("%s: resolved to %s/%v (dependency %q), want DATABASE_UNAVAILABLE", name, v.Code, v.Class, v.Dependency)
	}
	if v.Err == nil || v.Err.ErrorExtensions()["retryable"] != true {
		t.Errorf("%s: the outage is not marked retryable", name)
	}
	if v.Sentence() != "the database could not be reached" {
		t.Errorf("%s: the caller would read %q", name, v.Sentence())
	}
}

// What the server says when it cannot take the work is an outage; what it says about a statement is not
func TestOnlyTheStatesThatMeanTheServerCannotServeAreAnOutage(t *testing.T) {
	ctx := context.Background()
	for code, want := range map[string]bool{
		"08006": true,  // connection_failure
		"08P01": true,  // protocol_violation
		"53300": true,  // too_many_connections
		"53100": true,  // disk_full
		"57P01": true,  // admin_shutdown
		"57P02": true,  // crash_shutdown
		"57P03": true,  // cannot_connect_now
		"57014": false, // query_canceled: somebody stopped the statement, the server is fine
		"23505": false, // unique_violation
		"40001": false, // serialization_failure
		"42601": false, // syntax_error
		"55P03": false, // lock_not_available
	} {
		v := apperr.Resolve(ctx, fmt.Errorf("list products: %w", &pgconn.PgError{Code: code, Message: "the server's words"}))
		if got := v.Code == "DATABASE_UNAVAILABLE"; got != want {
			t.Errorf("SQLSTATE %s: an outage = %v (resolved %q), want %v", code, got, v.Code, want)
		}
	}
}

// A pool whose server is not there: nothing answers, and the caller reads that the database is down and that asking again can help
func TestAPoolThatCannotConnectIsADatabaseOutage(t *testing.T) {
	cfg, err := pgx.ParseConfig("postgres://nobody:nothing@127.0.0.1:1/nowhere?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	pool := stdlib.OpenDB(*cfg)
	t.Cleanup(func() { _ = pool.Close() })

	ctx := context.Background()
	_, err = pool.ExecContext(ctx, "SELECT 1")
	if err == nil {
		t.Fatal("a pool on a closed port answered")
	}
	isDatabaseOutage(t, "as the driver returned it", apperr.Resolve(ctx, err))

	// A service that stamps whatever it was handed INTERNAL has not hidden it, and its name is kept
	v := apperr.Resolve(ctx, apperr.WrapClass(fmt.Errorf("load cart: %w", err), apperr.ClassInternal, "cart.Service.Get"))
	isDatabaseOutage(t, "stamped INTERNAL", v)
	if v.Err.Op != "cart.Service.Get" {
		t.Errorf("op = %q, want the service's", v.Err.Op)
	}
}

// A server that goes away under a query: the connection is closed on it mid-statement
func TestAConnectionKilledUnderAQueryIsADatabaseOutage(t *testing.T) {
	conn := tracedPool(t, nil)
	watch := testdb.Require(t)
	ctx := applog.WithRequestID(context.Background(), "rid-killed")

	one, err := conn.Conn(ctx) // one connection, so the backend that is killed is the one the query runs on
	if err != nil {
		t.Fatalf("conn: %v", err)
	}
	defer one.Close() // already broken by then
	var pid int
	if err := one.QueryRowContext(ctx, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatalf("pid: %v", err)
	}
	time.AfterFunc(200*time.Millisecond, func() {
		_, _ = watch.ExecContext(context.Background(), "SELECT pg_terminate_backend($1)", pid)
	})
	_, err = one.ExecContext(ctx, "-- name: SleepUntilKilled :exec\nSELECT pg_sleep(30)")
	if err == nil {
		t.Fatal("the query outlived its connection")
	}
	v := apperr.Resolve(ctx, err)
	isDatabaseOutage(t, "killed mid-query", v)
	if v.Err.Op != "SleepUntilKilled" {
		t.Errorf("op = %q, want the query that was running", v.Err.Op)
	}
}

// The server answering a statement is the server working. None of these is an outage, whatever else they are
func TestAnAnswerFromTheServerIsNotAnOutage(t *testing.T) {
	conn := tracedPool(t, nil)
	watch := testdb.Require(t)
	bg := applog.WithRequestID(context.Background(), "rid-answers")

	table := "dbconn_uniq_" + uuid.NewString()[:8]
	if _, err := conn.ExecContext(bg, fmt.Sprintf(`CREATE TABLE %q (n int PRIMARY KEY)`, table)); err != nil {
		t.Fatalf("create: %v", err)
	}
	t.Cleanup(func() { _, _ = conn.ExecContext(context.Background(), fmt.Sprintf(`DROP TABLE IF EXISTS %q`, table)) })
	insert := fmt.Sprintf(`INSERT INTO %q (n) VALUES (1)`, table)
	if _, err := conn.ExecContext(bg, insert); err != nil {
		t.Fatalf("insert: %v", err)
	}
	_, err := conn.ExecContext(bg, insert)
	if err == nil {
		t.Fatal("the second insert did not violate the key")
	}
	if v := apperr.Resolve(bg, err); v.Dependency != "" || v.Class != apperr.ClassUnknown {
		t.Errorf("a unique violation resolved to %s/%v (dependency %q)", v.Code, v.Class, v.Dependency)
	}

	// A statement somebody else cancelled, while this request is still live: 57014 with nothing wrong with the context
	one, err := conn.Conn(bg)
	if err != nil {
		t.Fatalf("conn: %v", err)
	}
	defer one.Close()
	var pid int
	if err := one.QueryRowContext(bg, "SELECT pg_backend_pid()").Scan(&pid); err != nil {
		t.Fatalf("pid: %v", err)
	}
	time.AfterFunc(200*time.Millisecond, func() {
		_, _ = watch.ExecContext(context.Background(), "SELECT pg_cancel_backend($1)", pid)
	})
	_, err = one.ExecContext(bg, "SELECT pg_sleep(30)")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "57014" {
		t.Fatalf("the cancelled statement answered %v, want 57014", err)
	}
	if v := apperr.Resolve(bg, err); v.Dependency != "" || v.Code == apperr.CodeTimeout || v.Abandoned {
		t.Errorf("a statement cancelled under a live request resolved to %s (dependency %q, abandoned %v)", v.Code, v.Dependency, v.Abandoned)
	}

	// The request's own deadline is a timeout, never an outage
	ctx, cancel := context.WithTimeout(bg, 150*time.Millisecond)
	defer cancel()
	_, err = conn.ExecContext(ctx, "SELECT pg_sleep(30)")
	if v := apperr.Resolve(ctx, err); v.Code != apperr.CodeTimeout || v.Dependency != "" {
		t.Errorf("an expired context resolved to %s (dependency %q), want TIMEOUT", v.Code, v.Dependency)
	}
}

// A broken socket somewhere else in a request - a closed upload, a provider that hung up - is not the database's, however much it looks like one
func TestABrokenSocketNobodySawFailUnderAQueryIsNotTheDatabases(t *testing.T) {
	ctx := applog.WithRequestID(context.Background(), "rid-elsewhere")
	for name, err := range map[string]error{
		"an EOF":           fmt.Errorf("read upload: %w", io.EOF),
		"a network error":  &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")},
		"a closed network": fmt.Errorf("copy: %w", net.ErrClosed),
		"no rows":          sql.ErrNoRows,
	} {
		if v := apperr.Resolve(ctx, err); v.Dependency != "" {
			t.Errorf("%s resolved to %s, pinned on %q", name, v.Code, v.Dependency)
		}
	}
	// The same error under a query the tracer recorded is the database's
	broken := &net.OpError{Op: "read", Net: "tcp", Err: errors.New("connection reset by peer")}
	applog.RecordFault(ctx, applog.Fault{Err: broken, Query: "ListProducts", Origin: "catalog/repository.go:1"})
	v := apperr.Resolve(ctx, fmt.Errorf("list products: %w", broken))
	isDatabaseOutage(t, "under a recorded query", v)
	if v.Err.Op != "ListProducts" {
		t.Errorf("op = %q, want the query", v.Err.Op)
	}
}

var _ = dbconn.Bound // the classifier registers itself when this package is linked
