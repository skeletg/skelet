package graphqlx_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler/testserver"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/skeletg/skelet/apps/backend/core/internal/graphqlx"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

func pastDeadline(t *testing.T, ctx context.Context) context.Context {
	t.Helper()
	ctx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
	t.Cleanup(cancel)
	return ctx
}

func left(ctx context.Context) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

// Running out of time is not a bug in the resolver that happened to be running: it answers TIMEOUT, class UNAVAILABLE, however the error was wrapped on its way up
func TestAnOperationOutOfTimeAnswersTimeout(t *testing.T) {
	driver := errors.New("pq: canceling statement due to user request")
	for name, err := range map[string]error{
		"the context's own error": context.DeadlineExceeded,
		"the driver's cancel":     driver,
		"stamped INTERNAL":        apperr.WrapClass(fmt.Errorf("list: %w", context.DeadlineExceeded), apperr.ClassInternal, "catalog.Service.List"),
	} {
		log := applogtest.Capture(t)
		rep := &captured{}
		ctx := pastDeadline(t, resolverCtx("Products", ast.Query, "Query", "products"))

		admin := graphqlx.Presenter(graphqlx.SurfaceAdmin, graphqlx.WithReporter(rep))(ctx, err)
		if admin.Extensions["code"] != "TIMEOUT" || admin.Extensions["class"] != "UNAVAILABLE" {
			t.Errorf("%s: answered %v/%v, want TIMEOUT/UNAVAILABLE", name, admin.Extensions["code"], admin.Extensions["class"])
		}
		if admin.Message != "the request took too long" {
			t.Errorf("%s: the admin read %q", name, admin.Message)
		}
		if admin.Extensions["retryable"] != nil {
			t.Errorf("%s: a timeout is marked retryable", name)
		}
		recs := log.Named("graphql error")
		if len(recs) != 1 || recs[0].Level != slog.LevelError || recs[0].Text("code") != "TIMEOUT" {
			t.Fatalf("%s: logged %s", name, log)
		}
		if len(rep.errors) != 1 || rep.errors[0].Code != "TIMEOUT" || rep.errors[0].Class != apperr.ClassUnavailable {
			t.Errorf("%s: reported %+v, want the timeout once", name, rep.errors)
		}

		front := graphqlx.Presenter(graphqlx.SurfaceFront)(ctx, err)
		if front.Message != "internal error" || front.Extensions["code"] != "TIMEOUT" {
			t.Errorf("%s: the storefront read %q with code %v", name, front.Message, front.Extensions["code"])
		}
	}
}

func TestATimeoutKeepsTheServicesNameForTheOperation(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := resolverCtx("Products", ast.Query, "Query", "products")
	err := apperr.WrapClass(fmt.Errorf("list: %w", context.DeadlineExceeded), apperr.ClassInternal, "catalog.Service.List")
	got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(ctx, err)
	if got.Extensions["op"] != "catalog.Service.List" || got.Extensions["origin"] == nil {
		t.Errorf("extensions = %v, want the service's op and an origin", got.Extensions)
	}
	r := log.Named("graphql error")[0]
	if want := "catalog.Service.List: the request took too long (cause: catalog.Service.List: list: context deadline exceeded)"; r.Text("err") != want {
		t.Errorf("err = %q, want %q", r.Text("err"), want)
	}
}

// A closed tab is not an incident: one Info line with the request's id, and nothing for the reporter
func TestACallerWhoLeftIsLoggedAtInfoAndNotReported(t *testing.T) {
	for name, err := range map[string]error{
		"the context's own error": context.Canceled,
		"the driver's cancel":     errors.New("pq: canceling statement due to user request"),
		"stamped INTERNAL":        apperr.WrapClass(context.Canceled, apperr.ClassInternal, "order.Service.Place"),
	} {
		log := applogtest.Capture(t)
		rep := &captured{}
		ctx := left(resolverCtx("PlaceOrder", ast.Mutation, "Mutation", "placeOrder"))

		got := graphqlx.Presenter(graphqlx.SurfaceFront, graphqlx.WithReporter(rep))(ctx, err)
		if got.Extensions["code"] != "REQUEST_CANCELLED" || got.Extensions["class"] != "UNAVAILABLE" {
			t.Errorf("%s: answered %v/%v", name, got.Extensions["code"], got.Extensions["class"])
		}
		if n := len(log.Named("graphql error")); n != 0 {
			t.Errorf("%s: %d error lines for a caller who left: %s", name, n, log)
		}
		recs := log.Named("request abandoned")
		if len(recs) != 1 || recs[0].Level != slog.LevelInfo {
			t.Fatalf("%s: logged %s", name, log)
		}
		if recs[0].Text("request_id") != "rid-42" || recs[0].Text("gql_op") != "PlaceOrder" {
			t.Errorf("%s: the line does not say which request: %s", name, log)
		}
		if len(rep.errors) != 0 {
			t.Errorf("%s: %d events reported for a caller who left", name, len(rep.errors))
		}
		if len(log.At(slog.LevelError)) != 0 {
			t.Errorf("%s: an Error record reaches the reporter through the log bridge: %s", name, log)
		}
	}
}

// Nobody left and no deadline passed: something cancelled work it should not have, and that is a fault like any other
func TestACancellationWhileTheRequestIsLiveIsAFault(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := resolverCtx("Rates", ast.Query, "Query", "rates")
	got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(ctx, fmt.Errorf("fetch rates: %w", context.Canceled))
	if got.Extensions["code"] != "INTERNAL" || got.Extensions["class"] != "INTERNAL" {
		t.Errorf("answered %v/%v, want INTERNAL", got.Extensions["code"], got.Extensions["class"])
	}
	if len(log.Named("graphql error")) != 1 || len(log.Named("request abandoned")) != 0 {
		t.Errorf("logged %s", log)
	}
}

// An outage names its dependency in the answer's code, on the log line and to the reporter, and says that asking again can help
func TestAnOutageNamesItsDependency(t *testing.T) {
	cause := errors.New("dial tcp 10.0.0.5:6379: connect: connection refused")
	for name, err := range map[string]error{
		"as its seam built it": apperr.Outage(apperr.DepCache, "GET session", cause),
		"stamped INTERNAL":     apperr.WrapClass(apperr.Outage(apperr.DepCache, "GET session", cause), apperr.ClassInternal, "auth.Service.Session"),
	} {
		log := applogtest.Capture(t)
		rep := &captured{}
		ctx := resolverCtx("Me", ast.Query, "Query", "me")

		admin := graphqlx.Presenter(graphqlx.SurfaceAdmin, graphqlx.WithReporter(rep))(ctx, err)
		if admin.Extensions["code"] != "CACHE_UNAVAILABLE" || admin.Extensions["class"] != "UNAVAILABLE" || admin.Extensions["retryable"] != true {
			t.Errorf("%s: extensions = %v", name, admin.Extensions)
		}
		r := log.Named("graphql error")
		if len(r) != 1 || r[0].Text("dependency") != "cache" || r[0].Level != slog.LevelError {
			t.Fatalf("%s: logged %s", name, log)
		}
		if got := r[0].Text("err"); !strings.Contains(got, "connection refused") {
			t.Errorf("%s: the cause is not on the line: %q", name, got)
		}
		if len(rep.errors) != 1 || rep.errors[0].Code != "CACHE_UNAVAILABLE" {
			t.Fatalf("%s: reported %+v", name, rep.errors)
		}
		if dep, ok := apperr.DependencyOf(rep.errors[0]); !ok || dep != apperr.DepCache {
			t.Errorf("%s: the reporter cannot tell which dependency: %q", name, dep)
		}

		front := graphqlx.Presenter(graphqlx.SurfaceFront)(ctx, err)
		if front.Message != "internal error" || front.Extensions["code"] != "CACHE_UNAVAILABLE" || front.Extensions["retryable"] != true {
			t.Errorf("%s: the storefront read %q with %v", name, front.Message, front.Extensions)
		}
	}
}

// served runs fn the way a response is built: inside Summary, with the context the fields' errors are presented on
func served(ctx context.Context, s graphqlx.Surface, rep graphqlx.Reporter, fn func(ctx context.Context)) {
	graphqlx.Summary(s, graphqlx.WithReporter(rep))(ctx, func(ctx context.Context) *graphql.Response {
		fn(ctx)
		return &graphql.Response{}
	})
}

// A deadline cuts every field still running. Each is answered TIMEOUT; the operation is logged and reported once, with how many it cut
func TestAnOperationCutByItsDeadlineIsOneLine(t *testing.T) {
	log := applogtest.Capture(t)
	rep := &captured{}
	present := graphqlx.Presenter(graphqlx.SurfaceFront, graphqlx.WithReporter(rep))
	ctx := pastDeadline(t, resolverCtx("Home", ast.Query, "Query", "products"))

	served(ctx, graphqlx.SurfaceFront, rep, func(ctx context.Context) {
		for range 3 {
			if got := present(ctx, context.DeadlineExceeded); got.Extensions["code"] != "TIMEOUT" {
				t.Errorf("a cut field answered %v", got.Extensions["code"])
			}
		}
		if got := present(ctx, apperr.Invalid("page must be positive")); got.Extensions["code"] != "INVALID_INPUT" {
			t.Errorf("a refusal beside them answered %v", got.Extensions["code"])
		}
	})

	var timeouts, refusals int
	for _, r := range log.Named("graphql error") {
		switch r.Text("code") {
		case "TIMEOUT":
			timeouts++
			if r.Level != slog.LevelError || r.Text("fields_cut") != "3" || r.Text("request_id") != "rid-42" || r.Text("gql_op") != "Home" || r.Text("path") != "products" {
				t.Errorf("the operation's line: %s", log)
			}
		case "INVALID_INPUT":
			refusals++
		}
	}
	if timeouts != 1 || refusals != 1 {
		t.Errorf("%d timeout lines and %d refusal lines, want one of each: %s", timeouts, refusals, log)
	}
	if len(rep.errors) != 1 || rep.errors[0].Code != "TIMEOUT" {
		t.Errorf("reported %+v, want the timeout once", rep.errors)
	}
}

func TestAnOperationItsCallerLeftIsOneInfoLine(t *testing.T) {
	log := applogtest.Capture(t)
	rep := &captured{}
	present := graphqlx.Presenter(graphqlx.SurfaceAdmin, graphqlx.WithReporter(rep))
	ctx := left(resolverCtx("Orders", ast.Query, "Query", "orders"))

	served(ctx, graphqlx.SurfaceAdmin, rep, func(ctx context.Context) {
		for range 4 {
			_ = present(ctx, context.Canceled)
		}
	})

	recs := log.Named("request abandoned")
	if len(recs) != 1 || recs[0].Level != slog.LevelInfo || recs[0].Text("fields_cut") != "4" || recs[0].Text("request_id") != "rid-42" {
		t.Errorf("logged %s", log)
	}
	if len(log.At(slog.LevelError)) != 0 || len(rep.errors) != 0 {
		t.Errorf("a caller who left raised %d Error lines and %d events", len(log.At(slog.LevelError)), len(rep.errors))
	}
}

// An operation that failed nothing, or failed in other ways, gets no line from Summary
func TestSummaryIsSilentWhenNothingWasCut(t *testing.T) {
	log := applogtest.Capture(t)
	present := graphqlx.Presenter(graphqlx.SurfaceAdmin)
	served(resolverCtx("Orders", ast.Query, "Query", "orders"), graphqlx.SurfaceAdmin, nil, func(ctx context.Context) {
		_ = present(ctx, errors.New("boom"))
	})
	if len(log.Records()) != 1 || len(log.Named("graphql error")) != 1 {
		t.Errorf("logged %s", log)
	}
}

// Through gqlgen's own executor: the tally Summary puts in the response's context has to be the one the presenter finds from a field's
func TestTheExecutorHandsSummarysTallyToThePresenter(t *testing.T) {
	log := applogtest.Capture(t)
	rep := &captured{}
	srv := testserver.New()
	srv.AddTransport(transport.POST{})
	srv.AroundOperations(graphqlx.LogScope())
	srv.SetErrorPresenter(graphqlx.Presenter(graphqlx.SurfaceFront, graphqlx.WithReporter(rep)))
	srv.AroundResponses(graphqlx.Summary(graphqlx.SurfaceFront, graphqlx.WithReporter(rep)))
	srv.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
		for range 3 { // three fields the deadline cut, as their resolvers would return it
			graphql.AddError(ctx, fmt.Errorf("load: %w", context.DeadlineExceeded))
		}
		return next(ctx)
	})

	req := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(`{"query":"query Slow { name }"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	var out struct {
		Errors []struct {
			Extensions map[string]any `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	if len(out.Errors) != 3 {
		t.Fatalf("%d errors answered, want every field's: %s", len(out.Errors), rec.Body)
	}
	for _, e := range out.Errors {
		if e.Extensions["code"] != "TIMEOUT" || e.Extensions["class"] != "UNAVAILABLE" {
			t.Errorf("a cut field answered %v", e.Extensions)
		}
	}
	recs := log.Named("graphql error")
	if len(recs) != 1 || recs[0].Text("fields_cut") != "3" || recs[0].Text("code") != "TIMEOUT" || recs[0].Text("gql_op") != "Slow" {
		t.Errorf("want one line for the operation, logged %s", log)
	}
	if len(rep.errors) != 1 {
		t.Errorf("%d events reported, want one for the operation", len(rep.errors))
	}
}
