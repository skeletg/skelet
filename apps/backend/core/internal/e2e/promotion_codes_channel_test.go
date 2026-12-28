package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// Scenario: two stores each run a code with the same word, for different discounts. Each cart gets its own store's, a third store
// has no such code, and a cart whose code's rule is moved to another store is told the code is no longer available
func TestSameCodeOnTwoChannels(t *testing.T) {
	h := newHarness(t)
	ten, twenty, none := h.NewStore(t, 10, 3000), h.NewStore(t, 10, 3000), h.NewStore(t, 10, 3000)
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	word := strings.ToUpper("WELCOME" + uuid.NewString()[:6])

	codeRule := func(f *store, name string, bps int) promotion.Rule {
		t.Helper()
		return h.newRule(t, promotion.CreateRuleInput{
			Rule:    promotion.Rule{Slug: "e2e-" + uuid.NewString()[:8], Name: name, ChannelID: &f.Channel.ID, IsActive: true, RequiresCode: true},
			Actions: []promotion.Action{{Type: "core.percent_off_subtotal", Params: json.RawMessage(fmt.Sprintf(`{"bps":%d}`, bps))}},
		})
	}
	for f, bps := range map[*store]int{ten: 1000, twenty: 2000} {
		rule := codeRule(f, fmt.Sprintf("%d bps", bps), bps)
		if _, err := h.D.Promotion.CreateCode(h.Ctx, promotion.Code{RuleID: rule.ID, Code: word, IsActive: true}); err != nil {
			t.Fatalf("the same code on a second channel: %v", err)
		}
	}

	for _, c := range []struct {
		f    *store
		want int64
	}{{ten, 300}, {twenty, 600}} {
		cartID := h.NewGuestCart(t, c.f, 1)
		if _, err := h.D.Promotion.ApplyCode(h.Ctx, cartID, c.f.Channel.ID, word, nil); err != nil {
			t.Fatalf("apply on %s: %v", c.f.Channel.Slug, err)
		}
		o, err := h.TryPlace(t, c.f.Channel, cartID)
		if err != nil {
			t.Fatalf("place on %s: %v", c.f.Channel.Slug, err)
		}
		if o.DiscountAmount != c.want {
			t.Errorf("the order took %d off, want %d - its own store's discount", o.DiscountAmount, c.want)
		}
	}
	if _, err := h.D.Promotion.ApplyCode(h.Ctx, h.NewGuestCart(t, none, 1), none.Channel.ID, word, nil); !errors.Is(err, promotion.ErrCodeNotFound) {
		t.Errorf("a store with no such code: err = %v, want ErrCodeNotFound", err)
	}

	// A code on a cart, whose rule then moves to another store
	moving := codeRule(ten, "Moves away", 500)
	leaving := strings.ToUpper("LEAVING" + uuid.NewString()[:6])
	if _, err := h.D.Promotion.CreateCode(h.Ctx, promotion.Code{RuleID: moving.ID, Code: leaving, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	cartID := h.NewGuestCart(t, ten, 1)
	if _, err := h.D.Promotion.ApplyCode(h.Ctx, cartID, ten.Channel.ID, leaving, nil); err != nil {
		t.Fatalf("apply: %v", err)
	}
	applied := func(when string) map[string]any {
		t.Helper()
		data, errs := h.gqlPost(t, ts, ten.Channel.ID.String(), fmt.Sprintf(
			`{ cart(id: %q) { appliedCodes { code invalidatedCode subtotalDiscount } } }`, cartID))
		if len(errs) > 0 {
			t.Fatalf("%s: %v", when, errs)
		}
		rows := data["cart"].(map[string]any)["appliedCodes"].([]any)
		if len(rows) != 1 {
			t.Fatalf("%s: %d applied codes, want the one", when, len(rows))
		}
		return rows[0].(map[string]any)
	}
	if row := applied("before the move"); row["invalidatedCode"] != "" || row["subtotalDiscount"].(float64) != 150 {
		t.Errorf("before the move the cart reads %v, want 150 off and no reason", row)
	}
	// The word is taken where the first rule would land, so that move is refused - without saying by what
	taken, err := h.D.Promotion.GetRuleHydrated(h.Ctx, moving.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.D.Promotion.CreateCode(h.Ctx, promotion.Code{RuleID: moving.ID, Code: word + "X", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	blocker := codeRule(none, "Holds the word", 100)
	if _, err := h.D.Promotion.CreateCode(h.Ctx, promotion.Code{RuleID: blocker.ID, Code: word + "X", IsActive: true}); err != nil {
		t.Fatal(err)
	}
	taken.ChannelID = &none.Channel.ID
	if _, err := h.D.Promotion.UpdateRule(h.Ctx, promotion.UpdateRuleInput{Rule: taken}); !errors.Is(err, promotion.ErrCodeTaken) {
		t.Fatalf("a move onto a store that has one of the rule's codes: err = %v, want ErrCodeTaken", err)
	} else if strings.Contains(err.Error(), none.Channel.Slug) || strings.Contains(err.Error(), blocker.Slug) || strings.Contains(err.Error(), blocker.Name) {
		t.Errorf("the refusal names the other store or rule: %v", err)
	}
	taken.ChannelID = &twenty.Channel.ID
	if _, err := h.D.Promotion.UpdateRule(h.Ctx, promotion.UpdateRuleInput{Rule: taken}); err != nil {
		t.Fatalf("move the rule to another store: %v", err)
	}
	if row := applied("after the move"); row["invalidatedCode"] != "UNAVAILABLE" || row["subtotalDiscount"].(float64) != 0 {
		t.Errorf("after the move the cart reads %v, want UNAVAILABLE and nothing off", row)
	}
	h.Settle(t)
}
