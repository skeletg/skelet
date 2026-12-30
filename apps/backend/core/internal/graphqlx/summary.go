package graphqlx

import (
	"context"
	"log/slog"
	"sync"

	"github.com/99designs/gqlgen/graphql"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

type cutsKey struct{}

// cuts is what one response's fields have in common when the operation was cut as a whole: its deadline passed, or its caller left.
// Every field still running then fails the same way, so the presenter counts them here and Summary says it once
type cuts struct {
	mu        sync.Mutex
	timedOut  int
	abandoned int
	first     cutField      // the first field the deadline cut: the operation's line is written about it
	firstErr  *apperr.Error // what the reporter is handed for a timeout
	left      cutField      // the first field cut by the caller leaving
}

type cutField struct {
	op, origin, path, err string
}

func cutsOf(ctx context.Context) *cuts {
	c, _ := ctx.Value(cutsKey{}).(*cuts)
	return c
}

func (c *cuts) add(v apperr.Verdict, op, origin, path, err string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	f := cutField{op: op, origin: origin, path: path, err: err}
	if v.Abandoned {
		if c.abandoned == 0 {
			c.left = f
		}
		c.abandoned++
		return
	}
	if c.timedOut == 0 {
		c.first, c.firstErr = f, v.Err
	}
	c.timedOut++
}

// Summary writes the one line an operation cut as a whole is owed, after its response is built: a deadline that passed is a server fault, logged at Error with the number of fields
// it cut and sent to the reporter once; a caller who left is one Info line and nothing for the reporter. Without it the presenter says the same per field
func Summary(s Surface, opts ...Option) graphql.ResponseMiddleware {
	cfg := resolveOptions(opts)
	return func(ctx context.Context, next graphql.ResponseHandler) *graphql.Response {
		c := &cuts{}
		ctx = context.WithValue(ctx, cutsKey{}, c)
		resp := next(ctx)

		c.mu.Lock()
		defer c.mu.Unlock()
		if c.timedOut > 0 {
			attrs := []any{
				"surface", s.String(),
				"code", apperr.CodeTimeout,
				"class", apperr.ClassUnavailable.String(),
				"op", c.first.op,
				"origin", c.first.origin,
				"path", c.first.path,
				"fields_cut", c.timedOut,
				"err", c.first.err,
			}
			if applog.Value(ctx, "caller_kind") == "" {
				attrs = append(attrs, "caller_kind", "anonymous")
			}
			slog.ErrorContext(ctx, "graphql error", attrs...)
			if cfg.reporter != nil && c.firstErr != nil {
				cfg.reporter.CaptureAppError(ctx, c.firstErr)
			}
		}
		if c.abandoned > 0 {
			slog.InfoContext(ctx, "request abandoned",
				"surface", s.String(),
				"code", apperr.CodeRequestCancelled,
				"op", c.left.op,
				"path", c.left.path,
				"fields_cut", c.abandoned,
				"err", c.left.err,
			)
		}
		return resp
	}
}
