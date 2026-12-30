package graphqlx_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler/testserver"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/skeletg/skelet/apps/backend/core/internal/graphqlx"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

var deadlineSchema = gqlparser.MustLoadSchema(&ast.Source{Input: `
	type Query { products: String, cart: String }
	type Mutation { placeOrder: String, addToCart: String }
	type Subscription { notifications: String }
`})

// limitOf runs Deadline over one document and answers how long the context the resolvers would run on has left, and whether it has a limit at all
func limitOf(t *testing.T, def time.Duration, perField map[string]time.Duration, document string) (time.Duration, bool, context.Context) {
	t.Helper()
	doc, errs := gqlparser.LoadQueryWithRules(deadlineSchema, document, nil)
	if len(errs) > 0 {
		t.Fatalf("%s: %v", document, errs)
	}
	parent, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	ctx := graphql.WithOperationContext(parent, &graphql.OperationContext{Doc: doc, Operation: doc.Operations[0]})
	var ran context.Context
	graphqlx.Deadline(def, perField)(ctx, func(ctx context.Context) graphql.ResponseHandler {
		ran = ctx
		return nil
	})
	if ran == nil {
		t.Fatalf("%s: the operation never ran", document)
	}
	at, ok := ran.Deadline()
	return time.Until(at), ok, ran
}

func near(got, want time.Duration) bool { return got > want-2*time.Second && got <= want }

var checkout = map[string]time.Duration{"placeOrder": 60 * time.Second}

func TestAnOperationRunsUnderItsSurfacesDeadline(t *testing.T) {
	for _, document := range []string{`{ products }`, `query Home { products cart }`, `mutation { addToCart }`} {
		left, ok, ctx := limitOf(t, 20*time.Second, checkout, document)
		if !ok || !near(left, 20*time.Second) {
			t.Errorf("%s: %v left (limited: %v), want the surface's 20s", document, left, ok)
		}
		if ctx.Err() != nil {
			t.Errorf("%s: the context is already done: %v", document, ctx.Err())
		}
	}
}

// A field that waits on a payment gateway has a longer deadline of its own, and an operation that selects it runs under that one - however the document reaches the field
func TestAListedFieldRaisesItsOperationsDeadline(t *testing.T) {
	for _, document := range []string{
		`mutation { placeOrder }`,
		`mutation Pay { addToCart placeOrder }`,
		`mutation { ... on Mutation { placeOrder } }`,
		`mutation { ...Place } fragment Place on Mutation { placeOrder }`,
		`mutation { p: placeOrder }`,
	} {
		left, ok, _ := limitOf(t, 20*time.Second, checkout, document)
		if !ok || !near(left, 60*time.Second) {
			t.Errorf("%s: %v left, want the field's 60s", document, left)
		}
	}
}

// An operator who raises the surface's deadline above a field's own has not shortened that field's
func TestAListedFieldNeverShortensTheSurfacesDeadline(t *testing.T) {
	left, ok, _ := limitOf(t, 90*time.Second, checkout, `mutation { placeOrder }`)
	if !ok || !near(left, 90*time.Second) {
		t.Errorf("%v left, want the surface's 90s", left)
	}
}

func TestASubscriptionHasNoDeadline(t *testing.T) {
	if left, ok, _ := limitOf(t, 20*time.Second, checkout, `subscription { notifications }`); ok {
		t.Errorf("a subscription was given %v", left)
	}
}

// 0 is how an operator turns the deadline off, for the listed fields too
func TestZeroTurnsTheDeadlineOff(t *testing.T) {
	for _, document := range []string{`{ products }`, `mutation { placeOrder }`} {
		if left, ok, _ := limitOf(t, 0, checkout, document); ok {
			t.Errorf("%s: given %v with the deadline off", document, left)
		}
	}
}

func TestTheDeadlineNamesItselfAsTheCause(t *testing.T) {
	_, _, ctx := limitOf(t, 5*time.Millisecond, nil, `{ products }`)
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the context never ended")
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) || !errors.Is(context.Cause(ctx), graphqlx.ErrOperationDeadline) {
		t.Errorf("ended with %v, cause %v", ctx.Err(), context.Cause(ctx))
	}
}

// The timer does not outlive the request it was started for
func TestTheDeadlineIsLetGoWhenTheRequestEnds(t *testing.T) {
	doc, errs := gqlparser.LoadQueryWithRules(deadlineSchema, `{ products }`, nil)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	parent, end := context.WithCancel(context.Background())
	ctx := graphql.WithOperationContext(parent, &graphql.OperationContext{Doc: doc, Operation: doc.Operations[0]})
	var ran context.Context
	graphqlx.Deadline(time.Hour, nil)(ctx, func(ctx context.Context) graphql.ResponseHandler {
		ran = ctx
		return nil
	})
	end()
	select {
	case <-ran.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the operation's context outlived its request")
	}
	if !errors.Is(context.Cause(ran), context.Canceled) {
		t.Errorf("cause = %v, want the request's own end", context.Cause(ran))
	}
}

// Through gqlgen's executor, with a resolver that waits the way a statement does: it is stopped, the caller reads TIMEOUT, and the operation is logged once
func TestASlowOperationIsStoppedAndAnswersTimeout(t *testing.T) {
	log := applogtest.Capture(t)
	rep := &captured{}
	srv := testserver.New()
	srv.AddTransport(transport.POST{})
	srv.AroundOperations(graphqlx.LogScope())
	srv.AroundOperations(graphqlx.Deadline(30*time.Millisecond, nil))
	srv.SetErrorPresenter(graphqlx.Presenter(graphqlx.SurfaceFront, graphqlx.WithReporter(rep)))
	srv.AroundResponses(graphqlx.Summary(graphqlx.SurfaceFront, graphqlx.WithReporter(rep)))
	srv.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
		select {
		case <-ctx.Done(): // what database/sql and net/http return when their context ends
			graphql.AddError(ctx, ctx.Err())
		case <-time.After(10 * time.Second):
			t.Error("the resolver was never stopped")
		}
		return next(ctx)
	})

	req := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(`{"query":"query Slow { name }"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	started := time.Now()
	srv.ServeHTTP(rec, req)
	if took := time.Since(started); took > 5*time.Second {
		t.Errorf("answered after %v", took)
	}

	var out struct {
		Errors []struct {
			Message    string         `json:"message"`
			Extensions map[string]any `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	if len(out.Errors) != 1 || out.Errors[0].Extensions["code"] != "TIMEOUT" || out.Errors[0].Extensions["class"] != "UNAVAILABLE" || out.Errors[0].Message != "internal error" {
		t.Fatalf("answered %s", rec.Body)
	}
	recs := log.Named("graphql error")
	if len(recs) != 1 || recs[0].Text("code") != "TIMEOUT" || recs[0].Text("gql_op") != "Slow" || recs[0].Text("fields_cut") != "1" {
		t.Errorf("logged %s", log)
	}
	if len(rep.errors) != 1 || rep.errors[0].Code != "TIMEOUT" {
		t.Errorf("reported %+v", rep.errors)
	}
}

// The same server with the deadline off waits for the resolver, as it did before there was one
func TestWithTheDeadlineOffASlowOperationFinishes(t *testing.T) {
	srv := testserver.New()
	srv.AddTransport(transport.POST{})
	srv.AroundOperations(graphqlx.Deadline(0, nil))
	srv.SetErrorPresenter(graphqlx.Presenter(graphqlx.SurfaceFront))
	srv.AroundFields(func(ctx context.Context, next graphql.Resolver) (any, error) {
		select {
		case <-ctx.Done():
			graphql.AddError(ctx, ctx.Err())
		case <-time.After(80 * time.Millisecond):
		}
		return next(ctx)
	})
	req := httptest.NewRequest(http.MethodPost, "/graphql", strings.NewReader(`{"query":"{ name }"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), "errors") || !strings.Contains(rec.Body.String(), `"name":"test"`) {
		t.Errorf("answered %s", rec.Body)
	}
}
