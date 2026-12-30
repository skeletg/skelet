package dbconn

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// Every process that opens a pool through this package tells apperr.Resolve what its database being down looks like, so a refused connection reads DATABASE_UNAVAILABLE at whichever
// boundary it reaches - GraphQL, a plain endpoint, Signals' gRPC - and not INTERNAL
func init() { apperr.RegisterClassifier(outage) }

// outage answers an Outage for an error that says the database could not be reached, and passes on every other.
// It is the server being unreachable or refusing connections: a connection that could not be made, one the server closed, one that broke under a query.
// It is never the server answering a statement - a constraint, a syntax error, a cancelled statement (57014) - and never a context that ended, which Resolve names before it asks here
func outage(ctx context.Context, err error) (*apperr.Error, bool) {
	if err == nil || apperr.Ended(ctx) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil, false
	}
	fault, recorded := applog.FaultFor(ctx, err)
	if !unreachable(err, recorded) {
		return nil, false
	}
	return apperr.Outage(apperr.DepDatabase, fault.Query, err), true // the query's name when a query was running; a connection that never opened has none
}

func unreachable(err error, recorded bool) bool {
	if _, ok := errors.AsType[*pgconn.ConnectError](err); ok { // the pool could not open a connection: refused, no route, bad TLS, the server's own "too many connections" at startup
		return true
	}
	if answered, ok := errors.AsType[*pgconn.PgError](err); ok {
		return outageState(answered.Code) // the server said something; only these say it cannot serve
	}
	// No answer from the server at all. A broken socket is only called an outage under a query the tracer saw fail with this very error, so an io.EOF from somewhere else in a
	// resolver - a closed upload, a truncated body - is not pinned on the database
	return recorded && brokenConnection(err)
}

// The SQLSTATEs that mean the server cannot take the work: class 08 (connection exception), class 53 (insufficient resources - too many connections, out of memory, disk full),
// and the three operator-intervention states for a server going down or still coming up. 57014, query_canceled, is deliberately not among them
func outageState(code string) bool {
	switch {
	case strings.HasPrefix(code, "08"), strings.HasPrefix(code, "53"):
		return true
	case code == "57P01", code == "57P02", code == "57P03": // admin_shutdown, crash_shutdown, cannot_connect_now
		return true
	}
	return false
}

func brokenConnection(err error) bool {
	_, network := errors.AsType[*net.OpError](err)
	return network ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, net.ErrClosed) || errors.Is(err, driver.ErrBadConn)
}
