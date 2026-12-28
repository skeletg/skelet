package e2e

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// Scenario: two shoppers hold a code that can be used once. When the first one orders, the second one's cart says why its discount
// went - as a code the storefront words in the page's language, with the old English sentence beside it for a storefront that
// still prints that
func TestInvalidatedCodeOnTheCart(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 10, 3000)
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	once := int32(1)
	rule := h.newRule(t, promotion.CreateRuleInput{
		Rule:    promotion.Rule{Slug: "inv-" + uuid.NewString()[:8], Name: "Once only", ChannelID: &f.Channel.ID, IsActive: true, RequiresCode: true},
		Actions: []promotion.Action{{Type: "core.percent_off_subtotal", Params: json.RawMessage(`{"bps":1000}`)}},
	})
	code := strings.ToUpper("ONCE" + uuid.NewString()[:6])
	// The cap is the code's own: a cart reads that fresh every time, where a rule's cap is read with the rules, a few seconds behind
	if _, err := h.D.Promotion.Repo().CreateCode(h.Ctx, promotion.Code{RuleID: rule.ID, Code: code, IsActive: true, MaxUses: &once}); err != nil {
		t.Fatalf("create code: %v", err)
	}
	first, second := h.NewGuestCart(t, f, 1), h.NewGuestCart(t, f, 1)
	for _, cartID := range []uuid.UUID{first, second} {
		if _, err := h.D.Promotion.ApplyCode(h.Ctx, cartID, f.Channel.ID, code, nil); err != nil {
			t.Fatalf("apply code: %v", err)
		}
	}

	applied := func(when string) map[string]any {
		t.Helper()
		data, errs := h.gqlPost(t, ts, f.Channel.ID.String(), fmt.Sprintf(
			`{ cart(id: %q) { appliedCodes { code invalidatedCode invalidatedReason subtotalDiscount } } }`, second))
		if len(errs) > 0 {
			t.Fatalf("%s: %v", when, errs)
		}
		rows := data["cart"].(map[string]any)["appliedCodes"].([]any)
		if len(rows) != 1 {
			t.Fatalf("%s: %d applied codes, want the one", when, len(rows))
		}
		return rows[0].(map[string]any)
	}
	if row := applied("while the code is good"); row["invalidatedCode"] != "" || row["invalidatedReason"] != "" || row["subtotalDiscount"].(float64) != 300 {
		t.Errorf("while the code is good the cart reads %v, want no reason and 300 off", row)
	}

	if _, err := h.TryPlace(t, f.Channel, first); err != nil {
		t.Fatalf("place the first cart: %v", err)
	}
	row := applied("after the code's one use")
	if row["invalidatedCode"] != "USAGE_LIMIT_REACHED" || row["invalidatedReason"] != "usage limit reached" || row["subtotalDiscount"].(float64) != 0 {
		t.Errorf("after the code's one use the cart reads %v, want USAGE_LIMIT_REACHED, its sentence and nothing off", row)
	}
	h.Settle(t)
}
