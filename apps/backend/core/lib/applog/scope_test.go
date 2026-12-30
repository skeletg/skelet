package applog_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

func TestALineLoggedWithAContextCarriesItsScope(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := applog.WithRequestID(context.Background(), "rid-1")
	ctx = applog.With(ctx, "caller_kind", "admin", slog.String("channel_id", "ch-9"))

	slog.InfoContext(ctx, "with the context")
	applog.From(ctx).Warn("through From")
	slog.Info("with no context")

	for _, msg := range []string{"with the context", "through From"} {
		recs := log.Named(msg)
		if len(recs) != 1 {
			t.Fatalf("%q logged %d times", msg, len(recs))
		}
		r := recs[0]
		if r.Text("request_id") != "rid-1" || r.Text("caller_kind") != "admin" || r.Text("channel_id") != "ch-9" {
			t.Errorf("%q carries %v, want the request id, the caller and the channel", msg, r.Attrs)
		}
	}
	if got := log.Named("with no context")[0].Attrs; len(got) != 0 {
		t.Errorf("a line logged with no context carries %v", got)
	}
}

func TestTheInnermostAnswerWins(t *testing.T) {
	log := applogtest.Capture(t)
	outer := applog.With(context.Background(), "channel_id", "ch-1", "caller_kind", "anonymous")
	inner := applog.With(outer, "caller_kind", "customer")

	slog.InfoContext(inner, "inner")
	slog.InfoContext(outer, "outer")

	if r := log.Named("inner")[0]; r.Text("caller_kind") != "customer" || r.Text("channel_id") != "ch-1" || len(r.Attrs) != 2 {
		t.Errorf("inner carries %v", r.Attrs)
	}
	if r := log.Named("outer")[0]; r.Text("caller_kind") != "anonymous" {
		t.Errorf("the parent context was changed by a child: %v", r.Attrs)
	}
}

func TestWhatACallSiteSaysOutrightIsNotRepeated(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(applog.Scoped(slog.NewTextHandler(&buf, nil))))
	t.Cleanup(func() { slog.SetDefault(prev) })

	ctx := applog.WithRequestID(context.Background(), "from-the-scope")
	slog.InfoContext(ctx, "explicit", "request_id", "from-the-call")
	applog.From(ctx).With("request_id", "from-with").Info("derived")

	for line := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if n := strings.Count(line, "request_id="); n != 1 && strings.Contains(line, "msg=explicit") {
			t.Errorf("request_id appears %d times in %q", n, line)
		}
	}
	if !strings.Contains(buf.String(), "request_id=from-the-call") {
		t.Errorf("the call site's own value was dropped: %s", buf.String())
	}
}

func TestRequestID(t *testing.T) {
	if got := applog.RequestID(context.Background()); got != "" {
		t.Errorf("a bare context has request id %q", got)
	}
	ctx := applog.WithRequestID(context.Background(), "rid-7")
	if got := applog.RequestID(applog.With(ctx, "gql_op", "Orders")); got != "rid-7" {
		t.Errorf("RequestID = %q after more was added to the scope", got)
	}
	if applog.WithRequestID(ctx, "") != ctx {
		t.Error("an empty id replaced the scope")
	}
}

func TestARunHasAnIDOfItsOwn(t *testing.T) {
	log := applogtest.Capture(t)
	a := applog.NewRun(context.Background(), "scheduler")
	b := applog.NewRun(context.Background(), "scheduler")
	slog.InfoContext(a, "a")
	slog.InfoContext(b, "b")
	ra, rb := log.Named("a")[0], log.Named("b")[0]
	if ra.Text("run") != "scheduler" || len(ra.Text("run_id")) < 16 {
		t.Errorf("run a carries %v", ra.Attrs)
	}
	if ra.Text("run_id") == rb.Text("run_id") {
		t.Error("two runs share an id")
	}
	if applog.RequestID(a) != "" {
		t.Error("a run that no request started has a request id")
	}
}

func TestAnActiveTraceIsOnTheLineAndInAttrs(t *testing.T) {
	log := applogtest.Capture(t)
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid}))

	slog.ErrorContext(ctx, "traced")
	applog.From(ctx).Error("traced through From")
	for _, msg := range []string{"traced", "traced through From"} {
		if got := log.Named(msg)[0].Text("trace_id"); got != tid.String() {
			t.Errorf("%q: trace_id = %q, want %s", msg, got, tid)
		}
	}
	ctx = applog.WithRequestID(ctx, "rid-2")
	attrs := map[string]string{}
	for _, a := range applog.Attrs(ctx) {
		attrs[a.Key] = a.Value.String()
	}
	if attrs["trace_id"] != tid.String() || attrs["request_id"] != "rid-2" || len(attrs) != 2 {
		t.Errorf("Attrs = %v", attrs)
	}
	if applog.Attrs(context.Background()) != nil {
		t.Error("a bare context has attributes")
	}
}

func TestFromWithNothingToAddIsTheDefaultLogger(t *testing.T) {
	if applog.From(context.Background()) != slog.Default() {
		t.Error("From built a logger for a context that knows nothing")
	}
	if applog.From(applog.WithRequestID(context.Background(), "rid")) == slog.Default() {
		t.Error("From returned the default logger for a context with a scope")
	}
}

func TestFromPrefersTheContextTheCallGives(t *testing.T) {
	log := applogtest.Capture(t)
	a := applog.WithRequestID(context.Background(), "a")
	b := applog.WithRequestID(context.Background(), "b")
	applog.From(a).InfoContext(b, "which")
	applog.From(a).InfoContext(context.Background(), "fallback")
	if got := log.Named("which")[0].Text("request_id"); got != "b" {
		t.Errorf("request_id = %q, want the call's own context to win", got)
	}
	if got := log.Named("fallback")[0].Text("request_id"); got != "a" {
		t.Errorf("request_id = %q, want the bound context when the call's has no scope", got)
	}
}

func TestScopedWrapsOnce(t *testing.T) {
	base := slog.NewTextHandler(&bytes.Buffer{}, nil)
	once := applog.Scoped(base)
	if applog.Scoped(once) != once {
		t.Error("a scoped handler was wrapped again, which would write every attribute twice")
	}
	if applog.Inner(once) != slog.Handler(base) || applog.Inner(base) != slog.Handler(base) {
		t.Error("Inner did not return the handler underneath")
	}
}

func TestAnEmptyStringTakesAKeyBackOut(t *testing.T) {
	log := applogtest.Capture(t)
	signedIn := applog.With(context.Background(), "caller_kind", "admin", "caller_id", "a-1", "channel_id", "ch-1")
	revoked := applog.With(signedIn, "caller_kind", "", "caller_id", "")
	slog.InfoContext(revoked, "revoked")
	slog.InfoContext(signedIn, "signed in")
	if r := log.Named("revoked")[0]; len(r.Attrs) != 1 || r.Text("channel_id") != "ch-1" {
		t.Errorf("after the caller was taken out the line carries %v", r.Attrs)
	}
	if r := log.Named("signed in")[0]; r.Text("caller_id") != "a-1" {
		t.Errorf("the parent lost its caller: %v", r.Attrs)
	}
	if applog.Value(revoked, "caller_kind") != "" || applog.Value(signedIn, "caller_kind") != "admin" || applog.Value(context.Background(), "x") != "" {
		t.Error("Value does not read the scope")
	}
	if got := applog.With(context.Background(), "never_set", ""); len(applog.Attrs(got)) != 0 {
		t.Errorf("removing a key that was never there added %v", applog.Attrs(got))
	}
}
