package spinech

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/signals/internal/chtest"
)

// The store's connection to a server that is not there. Opening one dials nothing, so no ClickHouse is needed to stand it up
func deadServer(t *testing.T, addr string) driver.Conn {
	t.Helper()
	raw, err := clickhouse.Open(&clickhouse.Options{Addr: []string{addr}, DialTimeout: 2 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	return nameOutages(raw)
}

func isAnalyticsOutage(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: answered", name)
	}
	v := apperr.Resolve(context.Background(), fmt.Errorf("synapse overview: %w", err)) // as a store method hands it up
	if v.Code != "ANALYTICS_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepAnalytics {
		t.Fatalf("%s: resolved to %s/%v (dependency %q): %v", name, v.Code, v.Class, v.Dependency, apperr.Describe(err))
	}
	if v.Err.ErrorExtensions()["retryable"] != true {
		t.Errorf("%s: the outage is not marked retryable", name)
	}
	if got := v.Err.Message; got != "the analytics store could not be reached" {
		t.Errorf("%s: a caller would read %q", name, got)
	}
	if got := err.Error(); strings.Contains(got, "127.0.0.1") || strings.Contains(got, "refused") {
		t.Errorf("%s: the driver's words are in the error's own text: %q", name, got)
	}
}

// Every way the store asks ClickHouse for something names the outage when the server cannot be reached, and keeps the refused dial for the log
func TestAClickHouseThatCannotBeReachedIsTheAnalyticsOutage(t *testing.T) {
	ctx := context.Background()
	c := deadServer(t, "127.0.0.1:1")

	_, qerr := c.Query(ctx, "SELECT 1")
	var one uint8
	_, berr := c.PrepareBatch(ctx, "INSERT INTO analytics_events")
	for name, err := range map[string]error{
		"Query":           qerr,
		"QueryRow, Scan":  c.QueryRow(ctx, "SELECT 1").Scan(&one),
		"QueryRow, Err":   c.QueryRow(ctx, "SELECT 1").Err(),
		"Select":          c.Select(ctx, &[]struct{ N uint8 }{}, "SELECT 1 AS N"),
		"Exec":            c.Exec(ctx, "SYSTEM RELOAD DICTIONARY identity_map"),
		"PrepareBatch":    berr,
		"a second, later": c.Exec(ctx, "SELECT 1"),
	} {
		isAnalyticsOutage(t, name, err)
		if !strings.Contains(apperr.Describe(err), "connection refused") {
			t.Errorf("%s: the refused dial is not kept for the log: %q", name, apperr.Describe(err))
		}
	}
	if ae, _ := apperr.AsAppError(qerr); ae == nil || ae.Op != "query" {
		t.Errorf("the call is not named: %v", qerr)
	}
}

// A server that takes the connection and hangs up before it answers is as unreachable as one that refuses it
func TestAClickHouseThatHangsUpIsTheAnalyticsOutage(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			_ = conn.Close()
		}
	}()
	isAnalyticsOutage(t, "hung up at the handshake", deadServer(t, ln.Addr().String()).Exec(context.Background(), "SELECT 1"))
}

// What is not an outage: the server answering with an exception, a caller that left, this process closing its own pool, an empty result, a value that would not convert
func TestOnlyAnUnansweredCallIsAnOutage(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect: connection refused")}
	for name, tc := range map[string]struct {
		live bool
		err  error
		want bool
	}{
		"a dial refused":                      {true, fmt.Errorf("dial: %w", refused), true},
		"no connection within the timeout":    {true, clickhouse.ErrAcquireConnTimeout, true},
		"no address takes a connection":       {true, clickhouse.ErrAcquireConnNoAddress, true},
		"the server closed the socket":        {true, fmt.Errorf("query processing: failed to read packet: %w", io.EOF), true},
		"the socket broke mid-block":          {true, fmt.Errorf("read data: failed to decode block: %w", io.ErrUnexpectedEOF), true},
		"the driver's own dial deadline":      {true, fmt.Errorf("dial: %w", context.DeadlineExceeded), true},
		"a server exception":                  {true, &clickhouse.Exception{Code: 60, Message: "Table default.nope doesn't exist"}, false},
		"a server exception over a bad line":  {true, fmt.Errorf("%w: %w", &clickhouse.Exception{Code: 159, Message: "Timeout exceeded"}, refused), false},
		"a caller that left, socket and all":  {false, fmt.Errorf("read: %w", refused), false},
		"this process closing its pool":       {true, clickhouse.ErrConnectionClosed, false},
		"no row":                              {true, sql.ErrNoRows, false},
		"a column that would not convert":     {true, &clickhouse.OpError{Op: "Scan", ColumnName: "n", Err: errors.New("converting UInt64 to *string is unsupported")}, false},
		"a batch used twice":                  {true, clickhouse.ErrBatchAlreadySent, false},
		"nothing wrong, said by a store call": {true, errors.New("spinech: unknown funnel step"), false},
	} {
		if got := unreachable(tc.live, tc.err); got != tc.want {
			t.Errorf("%s: unreachable = %v, want %v", name, got, tc.want)
		}
		named := named(func() bool { return tc.live }, "query", tc.err)
		if _, isOutage := apperr.DependencyOf(named); isOutage != tc.want {
			t.Errorf("%s: named an outage = %v, want %v", name, isOutage, tc.want)
		}
		if !tc.want && named != tc.err { //nolint:errorlint // the very error the driver gave, not one like it
			t.Errorf("%s: the driver's error was changed: %v", name, named)
		}
	}
	if named(func() bool { return true }, "query", nil) != nil {
		t.Error("no error became one")
	}
	// The context is asked once the call has returned: one that ended while the query ran is ended, whatever it was when the query was sent
	ended := false
	slow := func() error { ended = true; return refused }
	if _, isOutage := apperr.DependencyOf(named(func() bool { return !ended }, "query", slow())); isOutage {
		t.Error("a context that ended while the call ran was read as it stood before the call")
	}
	if liveness(atItsDeadline{context.Background()})() {
		t.Error("a context at its deadline, a moment before its timer fires, still reads as running")
	}
	if !liveness(context.Background())() {
		t.Error("a context with no deadline reads as ended")
	}
}

// A context at its deadline whose own timer has not fired yet: Err is still nil, and the socket that carries its deadline fails at this instant
type atItsDeadline struct{ context.Context }

func (atItsDeadline) Deadline() (time.Time, bool) { return time.Now().Add(-time.Millisecond), true }

// Against a server that is there: the store reads through the wrapper, a query the server refuses passes as the driver gave it and stays a fault,
// a call cut by its own context is not the server's outage, and a pool with no connection to give within the dial timeout is
func TestAnAnsweringClickHouseIsNeverAnOutage(t *testing.T) {
	st := testStore(t)
	t.Cleanup(func() { _ = st.Close() })
	ctx := context.Background()

	var one uint8
	if err := st.conn.QueryRow(ctx, "SELECT 1").Scan(&one); err != nil || one != 1 {
		t.Fatalf("a plain read: %v (%d)", err, one)
	}

	_, err := st.conn.Query(ctx, "SELECT * FROM no_such_table_here")
	exc, answered := errors.AsType[*clickhouse.Exception](err)
	if !answered || exc.Code != 60 {
		t.Fatalf("a missing table answered %v", err)
	}
	if _, down := apperr.DependencyOf(err); down {
		t.Error("a bad query was named an outage")
	}
	if v := apperr.Resolve(ctx, fmt.Errorf("overview: %w", err)); v.Dependency != "" || v.Class == apperr.ClassUnavailable {
		t.Errorf("a bad query resolved to %q/%v (dependency %q): the contract would not answer it as the fault it is", v.Code, v.Class, v.Dependency)
	}
	if err := st.conn.QueryRow(ctx, "SELECT throwIf(1, 'refused by the server')").Scan(&one); err == nil {
		t.Error("throwIf answered")
	} else if _, down := apperr.DependencyOf(err); down {
		t.Errorf("a server exception at Scan was named an outage: %v", err)
	}

	// The driver puts the context's deadline on its socket, so the read fails at the deadline's very instant - now and then a moment before the context's own
	// timer has fired. It is the request running out of time every time, never the server's outage
	for i := range 10 {
		short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		err = st.conn.QueryRow(short, "SELECT sleep(2)").Scan(&one)
		if err == nil {
			t.Fatal("a two-second query answered inside 100ms")
		}
		if _, down := apperr.DependencyOf(err); down {
			t.Fatalf("attempt %d: a call cut by its own deadline was named an outage: %v", i, apperr.Describe(err))
		}
		if v := apperr.Resolve(short, err); v.Code != apperr.CodeTimeout {
			t.Fatalf("attempt %d: resolved to %q, want %s", i, v.Code, apperr.CodeTimeout)
		}
		cancel()
	}
}

func TestAPoolWithNoConnectionToGiveIsTheAnalyticsOutage(t *testing.T) {
	dsn, sep := chtest.DSN(t), "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	st, err := New(context.Background(), dsn+sep+"max_open_conns=1&dial_timeout=300ms")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	held := make(chan error, 1)
	go func() {
		var n uint8
		held <- st.conn.QueryRow(context.Background(), "SELECT sleep(2)").Scan(&n)
	}()
	time.Sleep(400 * time.Millisecond) // the one connection is out
	var n uint8
	err = st.conn.QueryRow(context.Background(), "SELECT 1").Scan(&n)
	isAnalyticsOutage(t, "the pool's one connection is busy", err)
	if !errors.Is(err, clickhouse.ErrAcquireConnTimeout) {
		t.Errorf("not the acquire timeout underneath: %v", apperr.Describe(err))
	}
	if err := <-held; err != nil {
		t.Errorf("the query that held the connection: %v", err)
	}
}
