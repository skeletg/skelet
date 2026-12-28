package e2e

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// Scenario: an admin asks the simulator why a rule did not fire on a store. With the store named, the trace walks the rules that
// store runs - its own, and a global one kept to it by a channel condition - where it used to walk neither
func TestSimulatorTraceForAChannel(t *testing.T) {
	h := newHarness(t)
	f := h.NewStoreWith(t, 5, 4000, "EUR")
	elsewhere := h.NewStore(t, 5, 4000)
	own := h.newRule(t, promotion.CreateRuleInput{
		Rule:    promotion.Rule{Slug: "sim-own-" + uuid.NewString()[:8], Name: "The store's own", ChannelID: &f.Channel.ID, IsActive: true},
		Actions: []promotion.Action{{Type: "core.fixed_off_subtotal", Params: json.RawMessage(`{"cents":500}`)}},
	})
	named := h.newRule(t, promotion.CreateRuleInput{
		Rule: promotion.Rule{Slug: "sim-named-" + uuid.NewString()[:8], Name: "Names the store", IsActive: true},
		Conditions: []promotion.Condition{{Type: "core.channel_in",
			Params: json.RawMessage(fmt.Sprintf(`{"slugs":[%q]}`, f.Channel.Slug))}},
		Actions: []promotion.Action{{Type: "core.percent_off_subtotal", Params: json.RawMessage(`{"bps":1000}`)}},
	})

	// A signed-in admin who may view promotions everywhere, over the real admin API
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	roleSlug := "sim-" + uuid.NewString()[:8]
	if _, err := h.D.Admin.CreateRole(h.Ctx, adminpkg.CreateRoleInput{Name: roleSlug, Slug: roleSlug,
		Scopes: []adminpkg.RolePermissionScopeInput{{PermissionSlug: "promotions.view"}}}); err != nil {
		t.Fatalf("create role: %v", err)
	}
	email := "sim-" + uuid.NewString()[:8] + "@example.com"
	if _, err := h.D.Admin.CreateAdmin(h.Ctx, email, "sim-e2e-password-1", "Sim", "Tester", []string{roleSlug}); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	login, errs := h.adminGqlAuthed(t, ts, "", `mutation($e: String!, $p: String!) { adminLogin(input: {email: $e, password: $p}) { accessToken } }`,
		map[string]any{"e": email, "p": "sim-e2e-password-1"})
	if len(errs) > 0 {
		t.Fatalf("adminLogin: %v", errs)
	}
	bearer, _ := login["adminLogin"].(map[string]any)["accessToken"].(string)

	type simulation struct {
		discount float64
		trace    map[string]bool // rule id -> matched
	}
	simulate := func(channelID *uuid.UUID) simulation {
		t.Helper()
		in := map[string]any{"subtotalCents": 4000, "lines": []any{map[string]any{"productSku": f.Product.SKU, "quantity": 1, "unitPriceCents": 4000}}}
		if channelID != nil {
			in["channelId"] = channelID.String()
		}
		data, errs := h.adminGqlAuthed(t, ts, bearer, `query($in: PromotionSimulationInput!) {
			simulatePromotion(input: $in) { subtotalDiscountCents trace { ruleId matched } } }`, map[string]any{"in": in})
		if len(errs) > 0 {
			t.Fatalf("simulate: %v", errs)
		}
		res := data["simulatePromotion"].(map[string]any)
		out := simulation{discount: res["subtotalDiscountCents"].(float64), trace: map[string]bool{}}
		for _, tr := range res["trace"].([]any) {
			row := tr.(map[string]any)
			out.trace[row["ruleId"].(string)] = row["matched"].(bool)
		}
		return out
	}
	matched := func(res simulation, id uuid.UUID) (found, matched bool) {
		matched, found = res.trace[id.String()]
		return found, matched
	}

	on := simulate(&f.Channel.ID)
	for name, id := range map[string]uuid.UUID{"the store's own rule": own.ID, "the rule that names the store": named.ID} {
		if found, ok := matched(on, id); !found || !ok {
			t.Errorf("on the store, %s: in the trace = %v, matched = %v, want both", name, found, ok)
		}
	}
	if on.discount != 500+400 {
		t.Errorf("on the store the simulation took %v off, want 900 - 5.00 from its own rule and 10%% from the one that names it", on.discount)
	}

	other := simulate(&elsewhere.Channel.ID)
	if found, _ := matched(other, own.ID); found {
		t.Error("another store's simulation walks this store's own rule")
	}
	if found, ok := matched(other, named.ID); !found || ok {
		t.Errorf("on another store the rule that names this one: in the trace = %v, matched = %v, want walked and unmet", found, ok)
	}

	// With no channel, as before: global rules only, and the one that names a store has none to match
	none := simulate(nil)
	if found, _ := matched(none, own.ID); found {
		t.Error("a simulation with no channel walks a channel's rule")
	}
	if found, ok := matched(none, named.ID); !found || ok {
		t.Errorf("with no channel the rule that names a store: in the trace = %v, matched = %v, want walked and unmet", found, ok)
	}
}
