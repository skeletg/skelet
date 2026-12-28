package promotion_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// A badge promises a discount, so it belongs only on a store that runs the rule, while the rule is on. A rule kept to another store
// by core.channel_in, or outside its core.schedule hours, badged every store's products all the same - the cart and the offers list
// already left it out
func TestShowsOnChannelAndSchedule(t *testing.T) {
	defer promotion.PinNowForTest(time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC))() // a Wednesday
	us := uuid.New()
	when := func(slug string, params any) promotion.Condition {
		raw, _ := json.Marshal(params)
		return promotion.Condition{Type: slug, Params: raw}
	}
	here := when("core.channel_in", map[string]any{"slugs": []string{"us"}})
	elsewhere := when("core.channel_in", map[string]any{"slugs": []string{"eu"}})
	weekends := when("core.schedule", map[string]any{"days": []int{6, 7}, "timezone": "UTC"})
	wednesdays := when("core.schedule", map[string]any{"days": []int{3}, "timezone": "UTC"})
	spend := when("core.cart_subtotal_range", map[string]any{"min_cents": 5000})
	vip := when("core.customer_group_in", map[string]any{"group_slugs": []string{"vip"}})
	thisProduct := when("core.cart_contains_sku", map[string]any{"skus": []string{"mug"}})
	otherProduct := when("core.cart_contains_sku", map[string]any{"skus": []string{"plate"}})
	all := func(c ...promotion.Condition) promotion.Condition {
		return when("core.all_of", map[string]any{"conditions": c})
	}
	anyOf := func(c ...promotion.Condition) promotion.Condition {
		return when("core.any_of", map[string]any{"conditions": c})
	}
	not := func(c promotion.Condition) promotion.Condition {
		return when("core.not", map[string]any{"condition": c})
	}

	svc := promotion.NewService(newFakeRepo())
	for _, c := range []struct {
		name  string
		conds []promotion.Condition
		want  bool
	}{
		{"no conditions", nil, true},
		{"kept to this store", []promotion.Condition{here}, true},
		{"kept to another store", []promotion.Condition{elsewhere}, false},
		{"inside its hours", []promotion.Condition{wednesdays}, true},
		{"outside its hours", []promotion.Condition{weekends}, false},
		{"another store, beside a product that matches", []promotion.Condition{thisProduct, elsewhere}, false},
		{"this store, for another product", []promotion.Condition{here, otherProduct}, false},
		{"all_of with another store", []promotion.Condition{all(elsewhere, spend)}, false},
		{"all_of with this store and something only a cart knows", []promotion.Condition{all(here, spend)}, true},
		{"any_of where every branch is ruled out", []promotion.Condition{anyOf(elsewhere, weekends)}, false},
		{"any_of with a branch only a cart can settle", []promotion.Condition{anyOf(elsewhere, spend)}, true},
		{"any_of with this store", []promotion.Condition{anyOf(elsewhere, here)}, true},
		{"not this store", []promotion.Condition{not(here)}, false},
		{"not another store", []promotion.Condition{not(elsewhere)}, true},
		{"not on weekends, on a Wednesday", []promotion.Condition{not(weekends)}, true},
		// A badge is the same for every visitor - who is looking is the cart's to decide, as it always was
		{"for one customer group", []promotion.Condition{vip}, true},
		// A type this build doesn't know - a plugin that is off - stays out of a badge's way, as it always did
		{"a condition type nobody registered", []promotion.Condition{when("acme.loyalty_tier", map[string]any{})}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			rule := promotion.Rule{ID: uuid.New(), IsActive: true, PillText: "Sale", Conditions: c.conds}
			if got := svc.ShowsOn(context.Background(), rule, promotion.ProductCandidate{ProductSKU: "mug"}, &us, "us"); got != c.want {
				t.Errorf("the badge shows = %v, want %v", got, c.want)
			}
		})
	}
}
