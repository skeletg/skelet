package graphqlx_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/skeletg/skelet/apps/backend/core/internal/graphqlx"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// A context shaped like the one a resolver's error is presented with: the request's scope, the operation, and the field that failed
func resolverCtx(name string, op ast.Operation, object, field string) context.Context {
	ctx := applog.WithRequestID(context.Background(), "rid-42")
	ctx = graphql.WithOperationContext(ctx, &graphql.OperationContext{
		OperationName: name,
		Operation:     &ast.OperationDefinition{Operation: op, Name: name},
	})
	scoped := ctx
	graphqlx.LogScope()(ctx, func(c context.Context) graphql.ResponseHandler {
		scoped = c
		return nil
	})
	return graphql.WithFieldContext(scoped, &graphql.FieldContext{
		Object: object,
		Field:  graphql.CollectedField{Field: &ast.Field{Name: field, Alias: field}},
	})
}

func TestAnErrorsLogLineSaysWhatHappened(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := resolverCtx("SaveRole", ast.Mutation, "Mutation", "updateRole")
	ctx = applog.With(ctx, "caller_kind", "admin", "caller_id", "admin-7", "channel_id", "ch-3")
	cause := errors.New("pq: connection refused")

	if got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(ctx, apperr.Internal("the role could not be saved").Because(cause)); got.Message != "the role could not be saved" {
		t.Errorf("the admin was answered %q: the cause is for the log", got.Message)
	}

	recs := log.Named("graphql error")
	if len(recs) != 1 {
		t.Fatalf("one error logged %d lines: %s", len(recs), log)
	}
	r := recs[0]
	for key, want := range map[string]string{
		"surface": "admin", "gql_op": "SaveRole", "gql_type": "mutation", "path": "updateRole",
		"code": "INTERNAL", "class": "INTERNAL", "request_id": "rid-42",
		"caller_kind": "admin", "caller_id": "admin-7", "channel_id": "ch-3",
		"op":  "Mutation.updateRole",
		"err": "the role could not be saved (cause: pq: connection refused)",
	} {
		if got := r.Text(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if r.Text("origin") == "" {
		t.Error("the line has no origin")
	}
	if r.Level != slog.LevelError {
		t.Errorf("a server fault logged at %v, want Error", r.Level)
	}
}

func TestTheServiceMethodNamesTheOperationWhenItAnnotatedTheError(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := resolverCtx("SaveRole", ast.Mutation, "Mutation", "updateRole")
	got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(ctx, apperr.WrapClass(errors.New("boom"), apperr.ClassInternal, "admin.Service.UpdateRole"))
	if op := log.Named("graphql error")[0].Text("op"); op != "admin.Service.UpdateRole" {
		t.Errorf("op = %q, want the service method that annotated the error", op)
	}
	if got.Extensions["op"] != "admin.Service.UpdateRole" {
		t.Errorf("extensions.op = %v", got.Extensions["op"])
	}
}

func TestTheResolverIsNotAnsweredAsTheOp(t *testing.T) {
	ctx := resolverCtx("SaveRole", ast.Mutation, "Mutation", "updateRole")
	got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(ctx, apperr.Invalid("role name cannot be empty"))
	if _, has := got.Extensions["op"]; has {
		t.Errorf("extensions.op = %v: the resolver's name is for the log, the admin already has the path", got.Extensions["op"])
	}
}

func TestARefusalFromNobodyIsLoggedOnceAtWarnAsAnonymous(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := resolverCtx("", ast.Query, "Query", "product")
	if got := graphqlx.Presenter(graphqlx.SurfaceFront)(ctx, apperr.NotFound("product")); got.Extensions["class"] != "NOT_FOUND" {
		t.Errorf("answered class %v", got.Extensions["class"])
	}

	recs := log.Records()
	if len(recs) != 1 {
		t.Fatalf("one refusal logged %d lines: %s", len(recs), log)
	}
	r := recs[0]
	if r.Level != slog.LevelWarn {
		t.Errorf("a refusal logged at %v, want Warn", r.Level)
	}
	if r.Text("caller_kind") != "anonymous" || r.Text("caller_id") != "" {
		t.Errorf("caller = %q/%q, want anonymous with no id", r.Text("caller_kind"), r.Text("caller_id"))
	}
	if r.Text("gql_type") != "query" || r.Text("gql_op") != "" {
		t.Errorf("an operation with no name logged gql_op=%q gql_type=%q", r.Text("gql_op"), r.Text("gql_type"))
	}
	if r.Text("channel_id") != "" {
		t.Errorf("a request that resolved no channel logged channel_id=%q", r.Text("channel_id"))
	}
}

func TestLogScopeWithNoOperationLeavesTheContextAlone(t *testing.T) {
	ctx := context.Background()
	called := false
	graphqlx.LogScope()(ctx, func(c context.Context) graphql.ResponseHandler {
		called = true
		if len(applog.Attrs(c)) != 0 {
			t.Errorf("scope = %v", applog.Attrs(c))
		}
		return nil
	})
	if !called {
		t.Fatal("the next handler never ran")
	}
}

type captureReporter struct {
	op  string
	ctx context.Context
}

func (c *captureReporter) CaptureAppError(ctx context.Context, ae *apperr.Error) {
	c.op, c.ctx = ae.Op, ctx
}
func (c *captureReporter) CapturePanic(context.Context, any) {}

func TestAFaultIsReportedWithANameAndTheScope(t *testing.T) {
	applogtest.Capture(t)
	rep := &captureReporter{}
	ctx := resolverCtx("Orders", ast.Query, "Query", "orders")
	if got := graphqlx.Presenter(graphqlx.SurfaceAdmin, graphqlx.WithReporter(rep))(ctx, errors.New("an error nobody classified")); got.Extensions["class"] != "INTERNAL" {
		t.Errorf("answered class %v", got.Extensions["class"])
	}
	if rep.op != "Query.orders" {
		t.Errorf("the reported error's op = %q, want the resolver when nothing annotated it", rep.op)
	}
	if applog.RequestID(rep.ctx) != "rid-42" || applog.Value(rep.ctx, "gql_op") != "Orders" {
		t.Errorf("the reporter was handed a context without the scope: %v", applog.Attrs(rep.ctx))
	}

	rep = &captureReporter{}
	if got := graphqlx.Presenter(graphqlx.SurfaceAdmin, graphqlx.WithReporter(rep))(ctx, apperr.Invalid("the admin's mistake")); got.Extensions["class"] != "VALIDATION" {
		t.Errorf("answered class %v", got.Extensions["class"])
	}
	if rep.ctx != nil {
		t.Error("a refusal was sent to the reporter")
	}
}

func TestTheQueryBehindAFaultIsOnItsLogLine(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := resolverCtx("Orders", ast.Query, "Query", "orders")
	failed := errors.New("pq: relation \"orders\" does not exist")
	applog.RecordFault(ctx, applog.Fault{Err: failed, Query: "ListOrders", Origin: "order/repository.go:88"})
	handled := errors.New("pq: duplicate key")
	applog.RecordFault(ctx, applog.Fault{Err: handled, Query: "CreateOrder", Origin: "order/repository.go:40"})

	if got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(ctx, apperr.WrapClass(failed, apperr.ClassInternal, "order.Service.List")); got.Extensions["class"] != "INTERNAL" {
		t.Fatalf("answered class %v", got.Extensions["class"])
	}
	r := log.Named("graphql error")[0]
	if r.Text("db_query") != "ListOrders" || r.Text("db_origin") != "order/repository.go:88" {
		t.Errorf("the line carries db_query=%q db_origin=%q", r.Text("db_query"), r.Text("db_origin"))
	}

	log = applogtest.Capture(t)
	if got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(ctx, apperr.Conflict("that order number is taken")); got.Extensions["class"] != "CONFLICT" {
		t.Fatalf("answered class %v", got.Extensions["class"])
	}
	if r := log.Named("graphql error")[0]; r.Text("db_query") != "" {
		t.Errorf("a refusal that wraps no failed query was given %q", r.Text("db_query"))
	}
}
