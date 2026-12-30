package applog

import (
	"context"
	"crypto/rand"
	"log/slog"
	"time"

	"go.opentelemetry.io/otel/trace"
)

type ctxKey struct{} // unexported, so the only way to put a scope on a context is With

// What a context knows about the work it carries. A scope is never changed once it is on a context: With copies it, so a goroutine holding the parent context keeps logging what the parent knew
type scope struct {
	attrs     []slog.Attr
	requestID string
	faults    *faultBox // shared by every scope copied from the first one, so a fault recorded deep in a call is found by the boundary that holds the request's context
}

func scopeOf(ctx context.Context) *scope {
	if ctx == nil {
		return nil
	}
	s, _ := ctx.Value(ctxKey{}).(*scope)
	return s
}

// With returns a context whose log lines carry these attributes as well - args as slog takes them, alternating keys and values or slog.Attr. A key the scope already has is replaced, so the innermost answer wins, and an empty string takes the key back out. Ids only: never an email, a name, a token or a request variable
func With(ctx context.Context, args ...any) context.Context {
	if len(args) == 0 {
		return ctx
	}
	if ctx == nil {
		ctx = context.Background()
	}
	// slog's own reading of args, so a key with no value and a stray non-string behave here as they do in a log call
	r := slog.NewRecord(time.Time{}, 0, "", 0)
	r.Add(args...)
	old := scopeOf(ctx)
	next := &scope{}
	if old == nil {
		next.faults = &faultBox{}
	} else {
		next.faults = old.faults
		next.requestID = old.requestID
		next.attrs = make([]slog.Attr, 0, len(old.attrs)+r.NumAttrs())
		next.attrs = append(next.attrs, old.attrs...)
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == requestIDKey {
			next.requestID = a.Value.String()
		}
		gone := a.Value.Kind() == slog.KindString && a.Value.String() == ""
		for i := range next.attrs {
			if next.attrs[i].Key == a.Key {
				if gone {
					next.attrs = append(next.attrs[:i], next.attrs[i+1:]...)
				} else {
					next.attrs[i] = a
				}
				return true
			}
		}
		if !gone {
			next.attrs = append(next.attrs, a)
		}
		return true
	})
	return context.WithValue(ctx, ctxKey{}, next)
}

const requestIDKey = "request_id"

// WithRequestID starts a request's scope: the id a caller can quote, on every line logged for it
func WithRequestID(ctx context.Context, id string) context.Context {
	if id == "" {
		return ctx
	}
	return With(ctx, requestIDKey, id)
}

// RequestID is the id of the request this context is serving, "" for work no request started
func RequestID(ctx context.Context) string {
	if s := scopeOf(ctx); s != nil {
		return s.requestID
	}
	return ""
}

// NewRun gives work that no request started an id of its own - a scheduled job, a worker's pass over a queue row - and names what kind of run it is, so its lines can be found together the way a request's can
func NewRun(ctx context.Context, kind string) context.Context {
	return With(ctx, "run_id", rand.Text(), "run", kind)
}

// Value is one attribute of the scope as text, "" when the context does not have it
func Value(ctx context.Context, key string) string {
	if s := scopeOf(ctx); s != nil {
		for _, a := range s.attrs {
			if a.Key == key {
				return a.Value.String()
			}
		}
	}
	return ""
}

// Attrs is everything the context knows: the scope, and the trace id while a trace is active. The handler writes it on each line, and the error reporter tags its events from it
func Attrs(ctx context.Context) []slog.Attr {
	if ctx == nil {
		return nil
	}
	s := scopeOf(ctx)
	sc := trace.SpanContextFromContext(ctx)
	if s == nil && !sc.HasTraceID() {
		return nil
	}
	var out []slog.Attr
	if s != nil {
		out = make([]slog.Attr, len(s.attrs), len(s.attrs)+1)
		copy(out, s.attrs)
	}
	if sc.HasTraceID() {
		out = append(out, slog.String("trace_id", sc.TraceID().String()))
	}
	return out
}

// From is a logger bound to ctx, to hand to code that takes a *slog.Logger and never sees the context: what it logs carries the scope exactly as slog.WarnContext(ctx, ...) does.
// Code that has the context logs with slog.WarnContext itself
func From(ctx context.Context) *slog.Logger {
	if ctx == nil || (scopeOf(ctx) == nil && !trace.SpanContextFromContext(ctx).HasTraceID()) {
		return slog.Default()
	}
	return slog.New(bound{inner: slog.Default().Handler(), ctx: ctx})
}

// Scoped wraps a handler so every record it handles gets the attributes of the context it was logged with. Setup installs it; a test that reads log output wraps its own handler the same way
func Scoped(inner slog.Handler) slog.Handler {
	if _, ok := inner.(scoped); ok {
		return inner
	}
	return scoped{inner: inner}
}

// Inner is the handler under a Scoped one, and the handler itself when it is not scoped - for wiring that has to fan a logger out and scope the whole fan rather than one branch of it
func Inner(h slog.Handler) slog.Handler {
	if s, ok := h.(scoped); ok {
		return s.inner
	}
	return h
}

type scoped struct{ inner slog.Handler }

func (h scoped) Enabled(ctx context.Context, level slog.Level) bool {
	return h.inner.Enabled(ctx, level)
}

func (h scoped) Handle(ctx context.Context, r slog.Record) error {
	attrs := Attrs(ctx)
	if len(attrs) == 0 {
		return h.inner.Handle(ctx, r)
	}
	said := map[string]bool{}
	r.Attrs(func(a slog.Attr) bool {
		said[a.Key] = true
		return true
	})
	r = r.Clone() // the record's attribute storage may be shared with a sibling handler
	for _, a := range attrs {
		if !said[a.Key] { // what the call site says outright is not repeated
			r.AddAttrs(a)
		}
	}
	return h.inner.Handle(ctx, r)
}

func (h scoped) WithAttrs(attrs []slog.Attr) slog.Handler {
	return scoped{inner: h.inner.WithAttrs(attrs)}
}

func (h scoped) WithGroup(name string) slog.Handler {
	return scoped{inner: h.inner.WithGroup(name)}
}

// The handler behind From: it hands its own context down when the call gave none worth having, so .Warn(...) and .WarnContext(ctx, ...) land the same attributes
type bound struct {
	inner slog.Handler
	ctx   context.Context // held, not passed: the logger From returns lives for one log call, inside the request the context belongs to
}

func (b bound) Enabled(ctx context.Context, level slog.Level) bool {
	return b.inner.Enabled(b.pick(ctx), level)
}

func (b bound) Handle(ctx context.Context, r slog.Record) error {
	return b.inner.Handle(b.pick(ctx), r)
}

func (b bound) WithAttrs(attrs []slog.Attr) slog.Handler {
	return bound{inner: b.inner.WithAttrs(attrs), ctx: b.ctx}
}

func (b bound) WithGroup(name string) slog.Handler {
	return bound{inner: b.inner.WithGroup(name), ctx: b.ctx}
}

func (b bound) pick(ctx context.Context) context.Context {
	if scopeOf(ctx) != nil {
		return ctx
	}
	return b.ctx
}
