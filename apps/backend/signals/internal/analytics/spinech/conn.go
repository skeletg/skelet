package spinech

import (
	"context"
	"errors"
	"io"
	"net"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// conn is the one place every call the store makes of ClickHouse passes, so it is the one place that can tell a server that could not be reached from a server that
// refused what it was asked. The first is the analytics store's outage, by name: the contract answers it Unavailable and core relays that as a suite it may ask again.
// The second - a bad query, a limit, a missing table - passes exactly as the driver gave it, and is a fault as it always was.
// What a read hands back is wrapped with it, since a row's error arrives at Scan and a stream can lose its connection half way through
// The calls the store makes are the ones named here. The driver's others (its deprecated AsyncInsert, the raw format streams) pass straight through: nothing uses them
type conn struct {
	driver.Conn
}

func nameOutages(c driver.Conn) driver.Conn { return &conn{Conn: c} }

func (c *conn) Query(ctx context.Context, query string, args ...any) (driver.Rows, error) {
	rs, err := c.Conn.Query(ctx, query, args...)
	if err != nil {
		return nil, named(liveness(ctx), "query", err)
	}
	return &rows{Rows: rs, live: liveness(ctx)}, nil
}

func (c *conn) QueryRow(ctx context.Context, query string, args ...any) driver.Row {
	return &row{Row: c.Conn.QueryRow(ctx, query, args...), live: liveness(ctx)}
}

func (c *conn) Select(ctx context.Context, dest any, query string, args ...any) error {
	return named(liveness(ctx), "query", c.Conn.Select(ctx, dest, query, args...))
}

func (c *conn) Exec(ctx context.Context, query string, args ...any) error {
	return named(liveness(ctx), "exec", c.Conn.Exec(ctx, query, args...))
}

func (c *conn) PrepareBatch(ctx context.Context, query string, opts ...driver.PrepareBatchOption) (driver.Batch, error) {
	b, err := c.Conn.PrepareBatch(ctx, query, opts...)
	if err != nil {
		return nil, named(liveness(ctx), "insert", err)
	}
	return &batch{Batch: b, live: liveness(ctx)}, nil
}

// Whether the call's context is still running when its error is read. A call cut by a request that ended is not the server's outage, whatever the socket said as it
// closed - and the driver puts the context's deadline on the socket, so "ended" is read from the clock too (apperr.Ended)
func liveness(ctx context.Context) func() bool {
	return func() bool { return !apperr.Ended(ctx) }
}

type rows struct {
	driver.Rows
	live func() bool
}

func (r *rows) Err() error   { return named(r.live, "query", r.Rows.Err()) }
func (r *rows) Close() error { return named(r.live, "query", r.Rows.Close()) }

type row struct {
	driver.Row
	live func() bool
}

func (r *row) Err() error                { return named(r.live, "query", r.Row.Err()) }
func (r *row) Scan(dest ...any) error    { return named(r.live, "query", r.Row.Scan(dest...)) }
func (r *row) ScanStruct(dest any) error { return named(r.live, "query", r.Row.ScanStruct(dest)) }

type batch struct {
	driver.Batch
	live func() bool
}

func (b *batch) Send() error  { return named(b.live, "insert", b.Batch.Send()) }
func (b *batch) Flush() error { return named(b.live, "insert", b.Batch.Flush()) }

// named is err as the store's caller should read it: the analytics store's outage when ClickHouse could not be reached, and err itself otherwise.
// Every method above calls it directly, so the outage's origin is the store's own line that made the call.
// live is asked here, once the call has returned, and not by the caller: an argument is evaluated before the call it sits beside, and whether the context was
// running before a query says nothing about why the query failed
func named(live func() bool, call string, err error) error {
	if err == nil || !unreachable(live(), err) {
		return err
	}
	return apperr.Outage(apperr.DepAnalytics, call, err).At(2)
}

// unreachable is the driver saying it never got an answer: no connection to be had within the dial timeout, no address that takes one, a dial refused, a socket that
// broke or closed under the call. A server exception is an answer, whatever it says. A pool this process closed is this process stopping, and nobody's outage
func unreachable(live bool, err error) bool {
	if !live {
		return false
	}
	if _, answered := errors.AsType[*clickhouse.Exception](err); answered {
		return false
	}
	if errors.Is(err, clickhouse.ErrAcquireConnTimeout) || errors.Is(err, clickhouse.ErrAcquireConnNoAddress) {
		return true
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	_, network := errors.AsType[net.Error](err) // a refused or timed-out dial, a reset, a broken pipe - and the driver's own dial deadline, which is not the caller's
	return network
}
