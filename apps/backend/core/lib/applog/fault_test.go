package applog_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

func TestAFaultIsFoundByTheErrorThatWrapsIt(t *testing.T) {
	request := applog.WithRequestID(context.Background(), "rid-1")
	deep := applog.With(request, "plugin", "x") // the query ran with a context derived from the request's
	failed := errors.New("pq: relation \"orders\" does not exist")
	applog.RecordFault(deep, applog.Fault{Err: failed, Query: "ListOrders", Origin: "order/repository.go:88"})

	got, ok := applog.FaultFor(request, fmt.Errorf("list orders: %w", failed))
	if !ok || got.Query != "ListOrders" || got.Origin != "order/repository.go:88" {
		t.Fatalf("FaultFor at the boundary = %+v, %v", got, ok)
	}
	if _, ok := applog.FaultFor(request, errors.New("pq: relation \"orders\" does not exist")); ok {
		t.Error("an error that only reads the same was matched: the match is by identity")
	}
	if _, ok := applog.FaultFor(request, nil); ok {
		t.Error("nil matched a fault")
	}
}

// A unique violation the repository answers with its own sentinel is handled: the sentinel does not wrap the driver's error, so nothing is attached to it
func TestAHandledFaultIsNotPinnedOnALaterError(t *testing.T) {
	ctx := applog.WithRequestID(context.Background(), "rid-1")
	violation := errors.New("duplicate key value violates unique constraint")
	applog.RecordFault(ctx, applog.Fault{Err: violation, Query: "CreateRole"})
	slugTaken := errors.New("role slug already exists")
	if _, ok := applog.FaultFor(ctx, slugTaken); ok {
		t.Error("the sentinel that replaced the driver's error was given its fault")
	}
	if _, ok := applog.FaultFor(ctx, errors.New("something else, later")); ok {
		t.Error("a later, unrelated error was given an earlier fault")
	}
}

func TestTheNewestMatchingFaultWins(t *testing.T) {
	ctx := applog.WithRequestID(context.Background(), "rid-1")
	failed := errors.New("pq: deadlock detected")
	applog.RecordFault(ctx, applog.Fault{Err: failed, Query: "First"})
	applog.RecordFault(ctx, applog.Fault{Err: failed, Query: "Retry"})
	if got, _ := applog.FaultFor(ctx, failed); got.Query != "Retry" {
		t.Errorf("FaultFor = %q, want the newest", got.Query)
	}
}

func TestFaultsAreBoundedAndTheOldestGoFirst(t *testing.T) {
	ctx := applog.NewRun(context.Background(), "outbox")
	var errs []error
	for i := range 40 {
		err := fmt.Errorf("failure %d", i)
		errs = append(errs, err)
		applog.RecordFault(ctx, applog.Fault{Err: err, Query: fmt.Sprint(i)})
	}
	if _, ok := applog.FaultFor(ctx, errs[0]); ok {
		t.Error("the oldest fault was kept past the bound")
	}
	if got, ok := applog.FaultFor(ctx, errs[39]); !ok || got.Query != "39" {
		t.Errorf("the newest fault was lost: %+v %v", got, ok)
	}
	if got, ok := applog.FaultFor(ctx, errs[24]); !ok || got.Query != "24" {
		t.Errorf("a fault inside the bound was lost: %+v %v", got, ok)
	}
}

func TestAContextWithNoScopeKeepsNothing(t *testing.T) {
	failed := errors.New("boom")
	applog.RecordFault(context.Background(), applog.Fault{Err: failed, Query: "Q"})
	if _, ok := applog.FaultFor(context.Background(), failed); ok {
		t.Error("a fault was kept with nowhere to keep it")
	}
	a := applog.WithRequestID(context.Background(), "a")
	b := applog.WithRequestID(context.Background(), "b")
	applog.RecordFault(a, applog.Fault{Err: failed, Query: "Q"})
	if _, ok := applog.FaultFor(b, failed); ok {
		t.Error("one request sees another request's fault")
	}
}
