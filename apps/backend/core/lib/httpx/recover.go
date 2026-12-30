package httpx

import (
	"context"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// Catches panics in handlers downstream and converts them into a structured 500 - the full stack is logged, and the client sees only request_id plus a generic message
// It sits OUTSIDE the gqlgen handler so panics in middleware (auth, channel, integration token parsing) are caught too, since gqlgen's own RecoverFunc only fires inside resolver execution
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// track whether downstream already sent headers - WriteHeader(500) after a partial response logs "superfluous WriteHeader" and delivers a truncated body under the ORIGINAL status, which reads as success to the client
		ww := &writeTracker{ResponseWriter: w}
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			err := panicAsError(rec)
			// RequestID runs inside this middleware, so the id it chose is on the response and not on this context - put
			// it there, and the line below and the answer carry the id the caller was given. A panic in a middleware
			// before RequestID leaves both empty
			ctx := r.Context()
			if RequestIDFromContext(ctx) == "" {
				ctx = applog.WithRequestID(ctx, w.Header().Get(HeaderRequestID))
			}
			slog.ErrorContext(ctx,
				"http panic recovered",
				"err", err.Error(),
				"path", r.URL.Path,
				"method", r.Method,
				"stack", string(debug.Stack()),
			)
			if !ww.wrote {
				// The body every endpoint answers an error with; the line above has said what happened, stack included
				e, _, _ := errorFieldsOf(context.WithoutCancel(ctx), err) // a panic is a fault whatever became of the request's deadline
				writeErrorBody(w, r.WithContext(ctx), http.StatusInternalServerError, e)
			}
		}()
		// A websocket upgrade needs the raw writer hijacked - writeTracker doesn't implement http.Hijacker, same reasoning as devDebugWriter in devdebug.go - the defer above still catches a panic on this path since it closes over w, not ww
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(ww, r)
	})
}

type writeTracker struct {
	http.ResponseWriter
	wrote bool
}

func (t *writeTracker) WriteHeader(code int) {
	t.wrote = true
	t.ResponseWriter.WriteHeader(code)
}

func (t *writeTracker) Write(b []byte) (int, error) {
	t.wrote = true
	return t.ResponseWriter.Write(b)
}

// Flush keeps streaming handlers (feeds, exports) working through the tracker
func (t *writeTracker) Flush() {
	if f, ok := t.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Normalises whatever was passed to panic() into an error the apperr layer can carry - strings and arbitrary values get wrapped, existing errors are reused
func panicAsError(rec any) error {
	switch v := rec.(type) {
	case error:
		return apperr.WrapClass(v, apperr.ClassInternal, "httpx.Recover")
	default:
		return apperr.WrapClass(
			apperr.Internalf("panic: %v", v),
			apperr.ClassInternal,
			"httpx.Recover",
		)
	}
}
