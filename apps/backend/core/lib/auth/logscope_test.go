package auth

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// Whoever a request is accepted as is named on every line logged for it: the kind and the id, and nothing a person could be recognised by
func TestAnAcceptedCallerIsInTheLogScope(t *testing.T) {
	admin, customer, token := uuid.New(), uuid.New(), uuid.New()
	for name, tc := range map[string]struct {
		ctx      context.Context
		kind, id string
	}{
		"an admin":       {WithAdmin(context.Background(), &Claims{AdminID: admin, Email: "jane@shop.test"}), "admin", admin.String()},
		"a customer":     {WithCustomer(context.Background(), &CustomerClaims{CustomerID: customer, Email: "sam@mail.test"}), "customer", customer.String()},
		"an integration": {WithApiToken(context.Background(), &ApiTokenClaims{TokenID: token, Name: "ERP sync"}), "integration", token.String()},
	} {
		log := applogtest.Capture(t)
		slog.WarnContext(tc.ctx, "refused")
		r := log.Named("refused")[0]
		if r.Text("caller_kind") != tc.kind || r.Text("caller_id") != tc.id {
			t.Errorf("%s: the line carries %v", name, r.Attrs)
		}
		if s := log.String(); strings.Contains(s, "@") || strings.Contains(s, "ERP sync") {
			t.Errorf("%s: the line names a person or a token: %s", name, s)
		}
	}
}

// A guard that finds the session revoked puts a nil claim on the context - the request goes on as anonymous, and its log lines must not keep naming the admin
func TestARevokedSessionIsNoLongerTheCaller(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := WithAdmin(context.Background(), &Claims{AdminID: uuid.New()})
	ctx = WithAdmin(ctx, nil)
	slog.WarnContext(ctx, "after revoke")
	if r := log.Named("after revoke")[0]; r.Text("caller_kind") != "" || r.Text("caller_id") != "" {
		t.Errorf("a revoked admin is still named: %v", r.Attrs)
	}
	ctx = WithCustomer(WithCustomer(context.Background(), &CustomerClaims{CustomerID: uuid.New()}), nil)
	slog.WarnContext(ctx, "after customer revoke")
	if r := log.Named("after customer revoke")[0]; r.Text("caller_kind") != "" {
		t.Errorf("a disabled customer is still named: %v", r.Attrs)
	}
}

func TestTheAdminMiddlewarePutsTheCallerInTheScope(t *testing.T) {
	keys := testAdminKeys(t)
	id := uuid.New()
	token, err := GenerateToken(id, uuid.New(), "jane@shop.test", false, keys, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	log := applogtest.Capture(t)
	h := AdminMiddleware(keys)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		slog.InfoContext(r.Context(), "served")
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/admin/graphql", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	h.ServeHTTP(httptest.NewRecorder(), req)
	if r := log.Named("served")[0]; r.Text("caller_kind") != "admin" || r.Text("caller_id") != id.String() {
		t.Errorf("the request's line carries %v", r.Attrs)
	}

	log = applogtest.Capture(t)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/admin/graphql", nil))
	if r := log.Named("served")[0]; r.Text("caller_kind") != "" {
		t.Errorf("a request with no token carries %v", r.Attrs)
	}
}
