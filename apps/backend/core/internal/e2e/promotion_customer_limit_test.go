package e2e

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/order"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// Scenario: an offer every store runs, once per customer. A shopper who used it on one store is still offered it on another - each
// store counts its own orders - and a signed-in customer's cart stops showing it as soon as the checkout would refuse it
func TestPerCustomerLimitPerChannel(t *testing.T) {
	h := newHarness(t)
	here, there := h.NewStore(t, 10, 3000), h.NewStore(t, 10, 3000)
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	once := int32(1)
	// One global rule for both stores - the channel condition only keeps it off the stores of the scenarios beside this one
	h.newRule(t, promotion.CreateRuleInput{
		Rule: promotion.Rule{Slug: "once-" + uuid.NewString()[:8], Name: "Once each", IsActive: true, PerCustomerLimit: &once},
		Conditions: []promotion.Condition{{Type: "core.channel_in",
			Params: json.RawMessage(fmt.Sprintf(`{"slugs":[%q,%q]}`, here.Channel.Slug, there.Channel.Slug))}},
		Actions: []promotion.Action{{Type: "core.percent_off_subtotal", Params: json.RawMessage(`{"bps":1000}`)}},
	})
	email := "returning-" + uuid.NewString()[:8] + "@e2e.test"
	place := func(f *store) order.Order {
		t.Helper()
		o, err := h.TryPlace(t, f.Channel, h.NewGuestCart(t, f, 1), func(in *order.PlaceOrderInput) { in.Email = email })
		if err != nil {
			t.Fatalf("place on %s: %v", f.Channel.Slug, err)
		}
		return o
	}
	if o := place(here); o.DiscountAmount != 300 {
		t.Fatalf("the first order took %d off, want 300", o.DiscountAmount)
	}
	if o := place(here); o.DiscountAmount != 0 {
		t.Errorf("a second order on the same store took %d off, want nothing - the offer is once per customer", o.DiscountAmount)
	}
	if o := place(there); o.DiscountAmount != 300 {
		t.Errorf("the first order on another store took %d off, want 300 - a store counts its own orders", o.DiscountAmount)
	}

	// The same shopper signs in on the first store. Their account has no orders, but their email has used the offer: the checkout
	// counts both, so the cart must too - or it shows a discount the order will not carry
	c, err := h.D.Customer.Register(h.Ctx, here.Channel.ID, email, "password123", "", "", nil)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	cartID := h.NewCustomerCart(t, here, c.ID, here.Product.SKU, 1)
	token := h.customerToken(t, c.ID, here.Channel.ID, email)
	data, errs := h.gqlPostAs(t, ts, here.Channel.ID.String(), token, fmt.Sprintf(`{ cart(id: %q) { appliedCodes { ruleName subtotalDiscount } } }`, cartID))
	if len(errs) > 0 {
		t.Fatalf("cart: %v", errs)
	}
	if rows := data["cart"].(map[string]any)["appliedCodes"].([]any); len(rows) != 0 {
		t.Errorf("the signed-in cart shows %v, want no offer - the checkout would drop it", rows)
	}
	o, err := h.TryPlace(t, here.Channel, cartID, func(in *order.PlaceOrderInput) {
		in.CustomerID = &c.ID
		in.Email = email
	})
	if err != nil {
		t.Fatalf("place the signed-in cart: %v", err)
	}
	if o.DiscountAmount != 0 {
		t.Errorf("the signed-in order took %d off, want nothing", o.DiscountAmount)
	}

	// A new customer on the other store is counted by their account alone until they order
	fresh, err := h.D.Customer.Register(h.Ctx, there.Channel.ID, "new-"+uuid.NewString()[:8]+"@e2e.test", "password123", "", "", nil)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	freshCart := h.NewCustomerCart(t, there, fresh.ID, there.Product.SKU, 1)
	data, errs = h.gqlPostAs(t, ts, there.Channel.ID.String(), h.customerToken(t, fresh.ID, there.Channel.ID, fresh.Email), fmt.Sprintf(`{ cart(id: %q) { appliedCodes { ruleName subtotalDiscount } } }`, freshCart))
	if len(errs) > 0 {
		t.Fatalf("cart: %v", errs)
	}
	if rows := data["cart"].(map[string]any)["appliedCodes"].([]any); len(rows) != 1 || rows[0].(map[string]any)["subtotalDiscount"].(float64) != 300 {
		t.Errorf("a customer who never used the offer sees %v, want it with 300 off", rows)
	}
	h.Settle(t)
}
