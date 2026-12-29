package dbconn

import (
	"context"
	"runtime"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/otelx"
)

// FailureTracer wraps an optional inner tracer and, when a query fails, records which query it was and the line that issued it on the context's log scope (applog.RecordFault) - the boundary that logs the error picks it up from there
// It logs nothing itself: a failed query is very often handled, and a unique violation a repository turns into a CONFLICT must not become an Error line. Safe with a nil inner
func FailureTracer(inner pgx.QueryTracer) pgx.QueryTracer {
	return &failureTracer{inner: inner}
}

type failureTracer struct {
	inner pgx.QueryTracer
}

type failedQueryKey struct{}

func (t *failureTracer) TraceQueryStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	ctx = context.WithValue(ctx, failedQueryKey{}, data.SQL) // the end hook is not told the statement
	if t.inner != nil {
		return t.inner.TraceQueryStart(ctx, conn, data)
	}
	return ctx
}

func (t *failureTracer) TraceQueryEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceQueryEndData) {
	if data.Err != nil {
		sql, _ := ctx.Value(failedQueryKey{}).(string)
		applog.RecordFault(ctx, applog.Fault{Err: data.Err, Query: otelx.QueryName(sql), Origin: issuedAt()})
	}
	if t.inner != nil {
		t.inner.TraceQueryEnd(ctx, conn, data)
	}
}

// The tracing hooks pgx looks for by interface. A wrapper that did not pass them on would silently switch the inner tracer's batch, prepare, connect and copy spans off
func (t *failureTracer) TraceBatchStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceBatchStartData) context.Context {
	if b, ok := t.inner.(pgx.BatchTracer); ok {
		return b.TraceBatchStart(ctx, conn, data)
	}
	return ctx
}

func (t *failureTracer) TraceBatchQuery(ctx context.Context, conn *pgx.Conn, data pgx.TraceBatchQueryData) {
	if data.Err != nil {
		applog.RecordFault(ctx, applog.Fault{Err: data.Err, Query: otelx.QueryName(data.SQL), Origin: issuedAt()})
	}
	if b, ok := t.inner.(pgx.BatchTracer); ok {
		b.TraceBatchQuery(ctx, conn, data)
	}
}

func (t *failureTracer) TraceBatchEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceBatchEndData) {
	if b, ok := t.inner.(pgx.BatchTracer); ok {
		b.TraceBatchEnd(ctx, conn, data)
	}
}

func (t *failureTracer) TracePrepareStart(ctx context.Context, conn *pgx.Conn, data pgx.TracePrepareStartData) context.Context {
	ctx = context.WithValue(ctx, failedQueryKey{}, data.SQL)
	if p, ok := t.inner.(pgx.PrepareTracer); ok {
		return p.TracePrepareStart(ctx, conn, data)
	}
	return ctx
}

func (t *failureTracer) TracePrepareEnd(ctx context.Context, conn *pgx.Conn, data pgx.TracePrepareEndData) {
	if data.Err != nil {
		sql, _ := ctx.Value(failedQueryKey{}).(string)
		applog.RecordFault(ctx, applog.Fault{Err: data.Err, Query: otelx.QueryName(sql), Origin: issuedAt()})
	}
	if p, ok := t.inner.(pgx.PrepareTracer); ok {
		p.TracePrepareEnd(ctx, conn, data)
	}
}

func (t *failureTracer) TraceConnectStart(ctx context.Context, data pgx.TraceConnectStartData) context.Context {
	if c, ok := t.inner.(pgx.ConnectTracer); ok {
		return c.TraceConnectStart(ctx, data)
	}
	return ctx
}

func (t *failureTracer) TraceConnectEnd(ctx context.Context, data pgx.TraceConnectEndData) {
	if c, ok := t.inner.(pgx.ConnectTracer); ok {
		c.TraceConnectEnd(ctx, data)
	}
}

func (t *failureTracer) TraceCopyFromStart(ctx context.Context, conn *pgx.Conn, data pgx.TraceCopyFromStartData) context.Context {
	if c, ok := t.inner.(pgx.CopyFromTracer); ok {
		return c.TraceCopyFromStart(ctx, conn, data)
	}
	return ctx
}

func (t *failureTracer) TraceCopyFromEnd(ctx context.Context, conn *pgx.Conn, data pgx.TraceCopyFromEndData) {
	if c, ok := t.inner.(pgx.CopyFromTracer); ok {
		c.TraceCopyFromEnd(ctx, conn, data)
	}
}

// What stands between the hook and the code that asked for the query: the driver, database/sql, the generated sqlc methods and this package. The first frame past them is the repository line
var plumbing = []string{
	"github.com/jackc/pgx/",
	"database/sql.",
	"database/sql/",
	"/internal/db/sqlc.",
	"/lib/dbconn.",
	"/lib/otelx.",
	"github.com/exaring/otelpgx",
}

// issuedAt is package/file.go:line of the first caller that is not plumbing, "" when the whole stack is
func issuedAt() string {
	var pcs [48]uintptr
	n := runtime.Callers(2, pcs[:])
	frames := runtime.CallersFrames(pcs[:n])
	for {
		frame, more := frames.Next()
		if frame.Function != "" && !isPlumbing(frame.Function) {
			return shortFile(frame.File) + ":" + strconv.Itoa(frame.Line)
		}
		if !more {
			return ""
		}
	}
}

func isPlumbing(function string) bool {
	if strings.HasPrefix(function, "runtime.") {
		return true
	}
	for _, p := range plumbing {
		if strings.Contains(function, p) {
			return true
		}
	}
	return false
}

// The last directory and the file: enough to find the line, and the same whether or not the build trimmed paths
func shortFile(file string) string {
	dir, name, found := strings.CutLast(file, "/")
	if !found {
		return file
	}
	if _, parent, found := strings.CutLast(dir, "/"); found {
		return parent + "/" + name
	}
	return file
}
