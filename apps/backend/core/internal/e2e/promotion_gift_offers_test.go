package e2e

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// Scenario: the cart tells a shopper about a free gift only when the order will include it, and by the product's name in the page's
// language. A gift sold on another store only, and one with nothing left, were both offered here - with a link - and then left out
// of the order without a word; and every gift was named by its SKU
func TestCartGiftOffers(t *testing.T) {
	h := newHarness(t)
	h.EnsureLocale(t, "de")
	f := h.NewStoreOpt(t, 10, 2200, func(in *channel.CreateChannelInput) {
		in.DefaultLocale = "en"
		in.Locales = []string{"en", "de"}
	})
	elsewhere := h.NewStore(t, 10, 2200)
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	chID := f.Channel.ID.String()

	grantable := h.AddProduct(t, f, 400, true, 5)
	if _, err := h.D.Catalog.UpsertProductContent(h.Ctx, grantable.ID, catalog.ProductContentInput{Locale: "de", Name: "Geschenkbecher"}); err != nil {
		t.Fatalf("name the gift in German: %v", err)
	}
	english, err := h.D.Catalog.GetProduct(h.Ctx, grantable.ID, "en")
	if err != nil || english.Content == nil {
		t.Fatalf("read the gift's English name: %v", err)
	}
	otherStoreOnly := h.AddProduct(t, elsewhere, 400, true, 5) // sold on the other store, not on this one
	soldOut := h.AddProduct(t, f, 400, true, 0)
	held := h.AddProduct(t, f, 400, true, 1) // the shopper takes the only unit, so three more can't be granted - but it is in the cart

	gift := func(sku string, qty int) promotion.Action {
		return promotion.Action{Type: "core.add_free_gift", Params: json.RawMessage(fmt.Sprintf(`{"product_sku":%q,"qty":%d}`, sku, qty))}
	}
	h.newRule(t, promotion.CreateRuleInput{
		Rule:    promotion.Rule{Slug: "gifts-" + uuid.NewString()[:8], Name: "Gifts", ChannelID: &f.Channel.ID, IsActive: true},
		Actions: []promotion.Action{gift(grantable.SKU, 1), gift(otherStoreOnly.SKU, 1), gift(soldOut.SKU, 1), gift(held.SKU, 3)},
	})

	data, errs := h.gqlPost(t, ts, chID, `mutation { createGuestCart { id } }`)
	if len(errs) > 0 {
		t.Fatalf("createGuestCart: %v", errs)
	}
	cartID := gqlField(t, data, "createGuestCart", "id")
	for _, sku := range []string{f.Product.SKU, held.SKU} {
		if _, errs := h.gqlPost(t, ts, chID, fmt.Sprintf(`mutation { addToCart(cartId: %q, sku: %q, quantity: 1) { id } }`, cartID, sku)); len(errs) > 0 {
			t.Fatalf("addToCart %s: %v", sku, errs)
		}
	}

	offered := func(loc string) map[string]map[string]any {
		t.Helper()
		data, errs := h.gqlPost(t, ts, chID, fmt.Sprintf(
			`{ cart(id: %q) { appliedCodes { ruleName freeGifts { sku name productId inCart } } } }`, cartID), map[string]string{"Locale": loc})
		if len(errs) > 0 {
			t.Fatalf("%s cart: %v", loc, errs)
		}
		out := map[string]map[string]any{}
		for _, a := range data["cart"].(map[string]any)["appliedCodes"].([]any) {
			for _, g := range a.(map[string]any)["freeGifts"].([]any) {
				row := g.(map[string]any)
				out[row["sku"].(string)] = row
			}
		}
		return out
	}

	german := offered("de")
	if _, ok := german[otherStoreOnly.SKU]; ok {
		t.Error("a gift sold only on another store is offered on this one's cart - the order would leave it out")
	}
	if _, ok := german[soldOut.SKU]; ok {
		t.Error("a gift with no stock is offered on the cart - the order would leave it out")
	}
	if g, ok := german[grantable.SKU]; !ok {
		t.Error("a gift this store sells and has in stock is missing from the cart")
	} else {
		if g["name"] != "Geschenkbecher" {
			t.Errorf("on a German cart the gift is named %q, want its German name", g["name"])
		}
		if g["productId"] != grantable.ID.String() || g["inCart"] != false {
			t.Errorf("the grantable gift reads %v, want its product id and not in the cart", g)
		}
	}
	// What the shopper already holds stays listed, as it always was - the cart says "you have it", not "you'll get it"
	if g, ok := german[held.SKU]; !ok || g["inCart"] != true {
		t.Errorf("a gift already in the cart reads %v (listed: %v), want it listed as in the cart", g, ok)
	}
	if len(german) != 2 {
		t.Errorf("the German cart offers %d gifts, want the grantable one and the one already in it: %v", len(german), german)
	}

	if g := offered("en")[grantable.SKU]; g["name"] != english.Content.Name {
		t.Errorf("on an English cart the gift is named %q, want %q", g["name"], english.Content.Name)
	}
}
