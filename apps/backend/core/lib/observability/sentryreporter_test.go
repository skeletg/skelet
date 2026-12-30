package observability

import (
	"context"
	"errors"
	"testing"

	"github.com/getsentry/sentry-go"
	"go.opentelemetry.io/otel/trace"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// A hub whose client hands every event to the test instead of sending it
func captureHub(t *testing.T) (context.Context, *[]*sentry.Event) {
	t.Helper()
	var events []*sentry.Event
	client, err := sentry.NewClient(sentry.ClientOptions{
		BeforeSend: func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			events = append(events, e)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("sentry client: %v", err)
	}
	hub := sentry.NewHub(client, sentry.NewScope())
	return sentry.SetHubOnContext(context.Background(), hub), &events
}

func TestAReportedFaultIsTaggedWithWhatTheScopeKnows(t *testing.T) {
	ctx, events := captureHub(t)
	tid, _ := trace.TraceIDFromHex("0af7651916cd43dd8448eb211c80319c")
	sid, _ := trace.SpanIDFromHex("b7ad6b7169203331")
	ctx = trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid}))
	ctx = applog.WithRequestID(ctx, "rid-9")
	ctx = applog.With(ctx, "gql_op", "PlaceOrder", "gql_type", "mutation", "caller_kind", "customer", "caller_id", "cust-1", "channel_id", "ch-2")

	(&sentryReporter{}).CaptureAppError(ctx, apperr.WrapClass(errors.New("pq: connection refused"), apperr.ClassInternal, "order.Service.Place"))

	if len(*events) != 1 {
		t.Fatalf("captured %d events, want 1", len(*events))
	}
	tags := (*events)[0].Tags
	for key, want := range map[string]string{
		"request_id": "rid-9", "gql_op": "PlaceOrder", "gql_type": "mutation",
		"caller_kind": "customer", "caller_id": "cust-1", "channel_id": "ch-2",
		"trace_id": tid.String(), "apperr.op": "order.Service.Place", "apperr.class": "INTERNAL",
	} {
		if tags[key] != want {
			t.Errorf("tag %s = %q, want %q (all: %v)", key, tags[key], want, tags)
		}
	}
}

func TestAFaultFromARequestNobodySignedInForIsTaggedAnonymous(t *testing.T) {
	ctx, events := captureHub(t)
	(&sentryReporter{}).CaptureAppError(applog.WithRequestID(ctx, "rid-1"), apperr.Internal("boom"))
	if got := (*events)[0].Tags["caller_kind"]; got != "anonymous" {
		t.Errorf("caller_kind = %q, want anonymous", got)
	}

	// A job's run has no caller to name
	ctx, events = captureHub(t)
	(&sentryReporter{}).CaptureAppError(applog.NewRun(ctx, "scheduler"), apperr.Internal("boom"))
	tags := (*events)[0].Tags
	if _, has := tags["caller_kind"]; has || tags["run"] != "scheduler" || tags["run_id"] == "" {
		t.Errorf("a run's event is tagged %v", tags)
	}
}

func TestALongTagValueIsCutToWhatSentryKeeps(t *testing.T) {
	ctx, events := captureHub(t)
	long := make([]byte, 500)
	for i := range long {
		long[i] = 'x'
	}
	(&sentryReporter{}).CaptureAppError(applog.With(ctx, "gql_op", string(long)), apperr.Internal("boom"))
	if got := len((*events)[0].Tags["gql_op"]); got != sentryTagValueMax {
		t.Errorf("tag value is %d long, want %d", got, sentryTagValueMax)
	}
}

func TestAReportedFaultNamesTheQueryBehindIt(t *testing.T) {
	ctx, events := captureHub(t)
	ctx = applog.WithRequestID(ctx, "rid-9")
	failed := errors.New("pq: relation does not exist")
	applog.RecordFault(ctx, applog.Fault{Err: failed, Query: "ListOrders", Origin: "order/repository.go:88"})

	(&sentryReporter{}).CaptureAppError(ctx, apperr.WrapClass(failed, apperr.ClassInternal, "order.Service.List"))
	tags := (*events)[0].Tags
	if tags["db.query"] != "ListOrders" || tags["db.origin"] != "order/repository.go:88" {
		t.Errorf("tags = %v", tags)
	}

	ctx, events = captureHub(t)
	(&sentryReporter{}).CaptureAppError(applog.WithRequestID(ctx, "rid-9"), apperr.Internal("no query behind this"))
	if _, has := (*events)[0].Tags["db.query"]; has {
		t.Errorf("an error with no failed query was tagged %v", (*events)[0].Tags)
	}
}

// One outage is one incident however many calls met it: the event says which dependency, and is fingerprinted by the outage's code
func TestAReportedOutageIsTaggedWithItsDependency(t *testing.T) {
	ctx, events := captureHub(t)
	out := apperr.Outage(apperr.DepDatabase, "ListProducts", errors.New("dial tcp 10.0.0.5:5432: connect: connection refused"))
	(&sentryReporter{}).CaptureAppError(ctx, out)
	(&sentryReporter{}).CaptureAppError(ctx, apperr.Internal("boom"))

	if len(*events) != 2 {
		t.Fatalf("captured %d events, want 2", len(*events))
	}
	outage, other := (*events)[0], (*events)[1]
	if outage.Tags["dependency"] != "database" || outage.Tags["apperr.code"] != "DATABASE_UNAVAILABLE" || outage.Tags["apperr.class"] != "UNAVAILABLE" {
		t.Errorf("the outage's tags: %v", outage.Tags)
	}
	if len(outage.Fingerprint) != 1 || outage.Fingerprint[0] != "DATABASE_UNAVAILABLE" {
		t.Errorf("fingerprint %v, want the outage's code alone", outage.Fingerprint)
	}
	if _, has := other.Tags["dependency"]; has {
		t.Errorf("a fault that is no outage is tagged with a dependency: %v", other.Tags)
	}
}
