package httpx

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// What a server fault is answered with on every surface: a frozen string, so the cause is in the log and nowhere else
const internalMessage = "internal error"

// The body a plain HTTP endpoint answers an error with. Its fields are the ones a GraphQL error carries in its extensions, so a client reads both with one parser
type errorBody struct {
	Error errorFields `json:"error"`
}

type errorFields struct {
	Code      string `json:"code"`
	Class     string `json:"class"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
	Field     string `json:"field,omitempty"` // the input at fault, when the error names one
}

// WriteError answers a request that failed: {"error":{"code","class","message","request_id"}} as application/json, and one log line.
// The status is the caller's, so an endpoint keeps the one it has always answered. Code and class are resolved the way the GraphQL presenter resolves them, and an error nobody classified is a server fault.
// A fault (INTERNAL, UNAVAILABLE) is answered "internal error" and its cause is logged at Error; a refusal's message is answered as written and logged at Warn.
// A request whose caller has gone is one Info line: nothing is wrong, and nobody reads the body.
// Call it once, before anything else is written - after the first byte the status is out and the body would land in the middle of another
func WriteError(w http.ResponseWriter, r *http.Request, status int, err error) {
	if err == nil {
		err = apperr.Internal("an error answer was asked for with no error").At(1)
	}
	ctx := r.Context()
	e, verdict, fault := errorFieldsOf(ctx, err)
	level := slog.LevelWarn
	if fault {
		level = slog.LevelError
	}
	attrs := []any{"status", status, "code", e.Code, "class", e.Class, "method", r.Method, "path", r.URL.Path}
	if ae := verdict.Err; ae != nil {
		if ae.Op != "" {
			attrs = append(attrs, "op", ae.Op)
		}
		if file, line := ae.Source(); line > 0 {
			attrs = append(attrs, "origin", filepath.Base(file)+":"+strconv.Itoa(line))
		}
	}
	if verdict.Sentence() != "" { // a rule named it - a deadline, an outage - and the log keeps the error it was said of
		attrs = append(attrs, "err", apperr.Describe(verdict.Err))
	} else {
		attrs = append(attrs, "err", apperr.Describe(err))
	}
	if verdict.Dependency != "" {
		attrs = append(attrs, "dependency", string(verdict.Dependency))
	}
	if q, ok := applog.FaultFor(ctx, err); ok { // the query behind the error, when one failed
		attrs = append(attrs, "db_query", q.Query, "db_origin", q.Origin)
	}
	if applog.Value(ctx, "caller_kind") == "" {
		attrs = append(attrs, "caller_kind", "anonymous")
	}
	if verdict.Abandoned { // the caller closed the connection: nobody reads the answer, and nothing is wrong with the server
		slog.InfoContext(ctx, "request abandoned", attrs...)
	} else {
		slog.Default().Log(ctx, level, "http error", attrs...)
	}

	writeErrorBody(w, r, status, e)
}

// errorFieldsOf is what err is answered with, what it resolved to, and whether it is a server fault. It is resolved the way the GraphQL presenter resolves it, so a deadline, a caller who left and an outage read the same on both
func errorFieldsOf(ctx context.Context, err error) (errorFields, apperr.Verdict, bool) {
	verdict := apperr.Resolve(ctx, err)
	code, class := verdict.Code, verdict.Class
	if class == apperr.ClassUnknown && errors.Is(err, sql.ErrNoRows) { // the same net the presenter has: an unmapped miss is a miss
		class = apperr.ClassNotFound
	}
	if class == apperr.ClassUnknown {
		class = apperr.ClassInternal
	}
	if code == "" { // classified and never given a code: the class is the most that can be said, and a body always has one
		code = class.String()
	}
	e := errorFields{Code: code, Class: class.String(), Message: err.Error()}
	if class == apperr.ClassInternal || class == apperr.ClassUnavailable {
		e.Message = internalMessage
		return e, verdict, true
	}
	var detailed interface{ ErrorExtensions() map[string]any }
	if errors.As(err, &detailed) {
		e.Field, _ = detailed.ErrorExtensions()["field"].(string)
	}
	return e, verdict, false
}

// writeErrorBody sends the answer and logs nothing - for WriteError, and for the two callers that have already said what happened in a line of their own
func writeErrorBody(w http.ResponseWriter, r *http.Request, status int, e errorFields) {
	e.RequestID = RequestIDFromContext(r.Context())
	h := w.Header()
	if e.RequestID == "" { // the failure came before the scope had an id: the header is what the caller sees
		e.RequestID = h.Get(HeaderRequestID)
	}
	h.Del("Content-Length") // a handler that sized its real answer before failing would cut this one short
	h.Del("Content-Encoding")
	h.Set("Content-Type", "application/json")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	out, _ := json.Marshal(errorBody{Error: e}) //nolint:errcheck // five strings always encode
	_, _ = w.Write(append(out, '\n'))
}

// Refuse is WriteError for a handler that has a decision and no error value: a missing token, a body over the limit, a method it does not take
func Refuse(w http.ResponseWriter, r *http.Request, status int, code string, class apperr.Class, msg string) {
	WriteError(w, r, status, apperr.New(code, class, msg).At(1)) //apperr:codes * whatever each call to Refuse names, which the scan reads at that call
}

// MethodNotAllowed refuses a method the endpoint does not take
func MethodNotAllowed(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusMethodNotAllowed, apperr.New("METHOD_NOT_ALLOWED", apperr.ClassValidation, "method not allowed").At(1))
}

// NotFound is http.NotFound in the error body: nothing is served at this path, or nothing the caller may know of
func NotFound(w http.ResponseWriter, r *http.Request) {
	WriteError(w, r, http.StatusNotFound, apperr.New("NOT_FOUND", apperr.ClassNotFound, "not found").At(1))
}

// Answer is WriteError without the log line. It is for a limiter doing its job - a rate limit, a renderer at capacity - where a line for every
// request turned away is the flood the limiter exists to stop, and for a handler that has already written a richer line of its own
func Answer(w http.ResponseWriter, r *http.Request, status int, err error) {
	e, _, _ := errorFieldsOf(r.Context(), err)
	writeErrorBody(w, r, status, e)
}

// TooManyRequests answers a request a rate limiter turned away: RATE_LIMITED, and no log line
func TooManyRequests(w http.ResponseWriter, r *http.Request) {
	Answer(w, r, http.StatusTooManyRequests, apperr.New("RATE_LIMITED", apperr.ClassRateLimited, "too many requests"))
}
