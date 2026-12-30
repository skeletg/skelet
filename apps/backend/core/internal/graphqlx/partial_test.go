package graphqlx_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/transport"

	"github.com/skeletg/skelet/apps/backend/core/graph/front"
	frontmodel "github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/graphqlx"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// Two storefront fields, as their resolvers would answer with search down: the one that needs it hands up the outage its seam named, the other does not need it
type searchIsDown struct{ front.QueryResolver }

func (searchIsDown) SearchOverview(context.Context, string) (*frontmodel.SearchOverview, error) {
	refused := errors.New("dial tcp 10.0.0.9:9200: connect: connection refused")
	return nil, fmt.Errorf("search overview: %w", apperr.Outage(apperr.DepSearch, "POST /products_en/_search", refused))
}

func (searchIsDown) GiftCardBalance(context.Context, string) (*frontmodel.GiftCardBalance, error) {
	return &frontmodel.GiftCardBalance{BalanceCents: 2500, CurrencyCode: "EUR", Active: true}, nil
}

type searchIsDownRoot struct{ front.ResolverRoot }

func (searchIsDownRoot) Query() front.QueryResolver { return searchIsDown{} }

// Over the real storefront schema and gqlgen's executor, wired as the server wires them: an outage costs the field that needed the dependency and nothing else
func TestAnOutageCostsOnlyTheFieldThatNeededTheDependency(t *testing.T) {
	log := applogtest.Capture(t)
	srv := handler.New(front.NewExecutableSchema(front.Config{Resolvers: searchIsDownRoot{}}))
	srv.AddTransport(transport.POST{})
	srv.AroundOperations(graphqlx.LogScope())
	srv.AroundOperations(graphqlx.Deadline(20*time.Second, nil))
	srv.SetErrorPresenter(graphqlx.Presenter(graphqlx.SurfaceFront))
	srv.AroundResponses(graphqlx.Summary(graphqlx.SurfaceFront))

	body := `{"query":"query Page { giftCardBalance(code: \"GIFT-1\") { balanceCents currencyCode } searchOverview(query: \"shoes\") { text } }"}`
	req := httptest.NewRequest(http.MethodPost, "/api/front/graphql", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)

	var out struct {
		Data struct {
			GiftCardBalance *struct {
				BalanceCents int    `json:"balanceCents"`
				CurrencyCode string `json:"currencyCode"`
			} `json:"giftCardBalance"`
			SearchOverview json.RawMessage `json:"searchOverview"`
		} `json:"data"`
		Errors []struct {
			Message    string         `json:"message"`
			Path       []any          `json:"path"`
			Extensions map[string]any `json:"extensions"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	if out.Data.GiftCardBalance == nil || out.Data.GiftCardBalance.BalanceCents != 2500 || out.Data.GiftCardBalance.CurrencyCode != "EUR" {
		t.Errorf("the field that did not need search was lost: %s", rec.Body)
	}
	if string(out.Data.SearchOverview) != "null" {
		t.Errorf("the field that needed search answered %s", out.Data.SearchOverview)
	}
	if len(out.Errors) != 1 {
		t.Fatalf("%d errors, want the one field's: %s", len(out.Errors), rec.Body)
	}
	e := out.Errors[0]
	if e.Extensions["code"] != "SEARCH_UNAVAILABLE" || e.Extensions["class"] != "UNAVAILABLE" || e.Extensions["retryable"] != true {
		t.Errorf("extensions = %v", e.Extensions)
	}
	if len(e.Path) != 1 || e.Path[0] != "searchOverview" {
		t.Errorf("path = %v", e.Path)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.9") || strings.Contains(rec.Body.String(), "_search") {
		t.Errorf("the shopper was told where search lives: %s", rec.Body)
	}
	lines := log.Named("graphql error")
	if len(lines) != 1 || lines[0].Text("dependency") != "search" || lines[0].Text("gql_op") != "Page" || !strings.Contains(lines[0].Text("err"), "connection refused") {
		t.Errorf("want one line naming the dependency and the refused dial, logged %s", log)
	}
}
