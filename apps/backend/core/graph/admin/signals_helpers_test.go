package admin

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/skeletg/skelet/apps/backend/core/internal/signalsclient"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestSignalsErrCodes(t *testing.T) {
	cases := []struct {
		err   error
		code  string
		class apperr.Class
	}{
		{status.Error(codes.NotFound, "x"), "SIGNALS_NOT_FOUND", apperr.ClassNotFound},
		{status.Error(codes.InvalidArgument, "x"), "SIGNALS_INVALID_ARGUMENT", apperr.ClassValidation},
		{status.Error(codes.PermissionDenied, "x"), "SIGNALS_PERMISSION_DENIED", apperr.ClassForbidden},
		{status.Error(codes.Internal, "x"), "SIGNALS_INTERNAL", apperr.ClassInternal},
		{status.Error(codes.Unavailable, "dial tcp"), "SIGNALS_UNAVAILABLE", apperr.ClassUnavailable},
		{status.Error(codes.DeadlineExceeded, "x"), "SIGNALS_UNAVAILABLE", apperr.ClassUnavailable},
		// Every class the suite answers travels as one status, and comes back as that class
		{status.Error(codes.Unauthenticated, "x"), "SIGNALS_UNAUTHENTICATED", apperr.ClassAuth},
		{status.Error(codes.Aborted, "x"), "SIGNALS_ABORTED", apperr.ClassConflict},
		{status.Error(codes.AlreadyExists, "x"), "SIGNALS_ALREADY_EXISTS", apperr.ClassConflict},
		{status.Error(codes.FailedPrecondition, "x"), "SIGNALS_FAILED_PRECONDITION", apperr.ClassValidation},
		{status.Error(codes.ResourceExhausted, "x"), "SIGNALS_RESOURCE_EXHAUSTED", apperr.ClassRateLimited},
		// What the suite's net answers for an error its handler did not map: a fault, and never the caller's to correct
		{status.Error(codes.Internal, "internal error"), "SIGNALS_INTERNAL", apperr.ClassInternal},
		{status.Error(codes.Unknown, "x"), "SIGNALS_UNKNOWN", apperr.ClassInternal},
	}
	for _, c := range cases {
		got := signalsErr(c.err)
		if apperr.CodeOf(got) != c.code || apperr.ClassOf(got) != c.class {
			t.Errorf("%v: got %s/%s, want %s/%s", c.err, apperr.CodeOf(got), apperr.ClassOf(got), c.code, c.class)
		}
	}
	plain := errors.New("not a status")
	if got := signalsErr(plain); !errors.Is(got, plain) {
		t.Errorf("a non-status error must pass through, got %v", got)
	}
	if signalsErr(nil) != nil {
		t.Error("nil must stay nil")
	}
}

// A suite that cannot be reached, or that answers it cannot serve for now, is worth asking again; one that ran out of time, or is not wired at all, is not
func TestOnlyAnUnreachableSuiteIsMarkedRetryable(t *testing.T) {
	down := signalsErr(status.Error(codes.Unavailable, "the analytics store could not be reached"))
	v := apperr.Resolve(context.Background(), down)
	if v.Code != "SIGNALS_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepSignals || v.Err.ErrorExtensions()["retryable"] != true {
		t.Errorf("an unreachable suite resolved to %s/%v (dependency %q, extensions %v)", v.Code, v.Class, v.Dependency, v.Err.ErrorExtensions())
	}
	if got := apperr.Describe(down); !strings.Contains(got, "the analytics store could not be reached") {
		t.Errorf("what the suite said is not kept for the log: %q", got)
	}
	for name, err := range map[string]error{
		"out of time": status.Error(codes.DeadlineExceeded, "context deadline exceeded"),
		"not wired":   signalsclient.ErrUnavailable,
	} {
		v := apperr.Resolve(context.Background(), signalsErr(err))
		if v.Code != "SIGNALS_UNAVAILABLE" || v.Dependency != "" || (v.Err != nil && v.Err.ErrorExtensions()["retryable"] != nil) {
			t.Errorf("%s: resolved to %s (dependency %q)", name, v.Code, v.Dependency)
		}
	}
}

func TestMarkSignalsRelayed(t *testing.T) {
	markSignalsRelayed(context.Background()) // outside a resolver it must not panic

	ctx := graphql.WithResponseContext(context.Background(), graphql.DefaultErrorPresenter, nil)
	ctx = graphql.WithFieldContext(ctx, &graphql.FieldContext{})
	markSignalsRelayed(ctx)
	markSignalsRelayed(ctx)
	if v := graphql.GetExtensions(ctx)[signalsRelayedExtension]; v != true {
		t.Fatalf("extension = %v, want true", v)
	}
}
