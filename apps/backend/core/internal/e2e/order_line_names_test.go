package e2e

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
	"github.com/skeletg/skelet/apps/backend/core/internal/order"
)

// The first line of a cart or order answer, with the names it carries
type wireLine struct {
	sku, name, optionTitle, valueLabel string
}

func wireLines(t *testing.T, obj any) map[string]wireLine {
	t.Helper()
	m, ok := obj.(map[string]any)
	if !ok {
		t.Fatalf("no object to read lines from: %v", obj)
	}
	raw, _ := m["lines"].([]any)
	out := make(map[string]wireLine, len(raw))
	for _, r := range raw {
		l, _ := r.(map[string]any)
		wl := wireLine{}
		wl.sku, _ = l["sku"].(string)
		wl.name, _ = l["name"].(string)
		if opts, _ := l["options"].([]any); len(opts) > 0 {
			o, _ := opts[0].(map[string]any)
			wl.optionTitle, _ = o["optionTitle"].(string)
			wl.valueLabel, _ = o["valueLabel"].(string)
		}
		out[wl.sku] = wl
	}
	return out
}

const lineNames = `lines { sku name options { optionTitle valueLabel } }`

// Scenario: an order names what was bought in the language it was placed in - the product, and the options picked on it. A cart line used to carry the SKU where a name goes, with the cart page looking the real one up as it rendered, so the order copied the SKU and its page, its mail and its invoice all printed that
func TestOrderLinesAreNamedInTheOrdersLanguage(t *testing.T) {
	h := newHarness(t)
	f := h.bilingualStore(t, 10, 2300)
	h.addFlatShipping(t, f, 0, 0)
	if _, err := h.D.Catalog.UpsertProductContent(h.Ctx, f.Product.ID, catalog.ProductContentInput{Locale: "de", Name: "Werkzeug DE"}); err != nil {
		t.Fatalf("de product name: %v", err)
	}
	opt, values := h.addSelectOption(t, f.Product.ID, "Mounting", false, 500)
	if _, err := h.D.Catalog.UpsertProductOptionContent(h.Ctx, catalog.UpsertProductOptionContentInput{OptionID: opt.ID, Locale: "de", Title: "Montage"}); err != nil {
		t.Fatalf("de option title: %v", err)
	}
	if _, err := h.D.Catalog.UpsertProductOptionValueContent(h.Ctx, catalog.UpsertProductOptionValueContentInput{ValueID: values[0].ID, Locale: "de", Title: "Mit Montage"}); err != nil {
		t.Fatalf("de value title: %v", err)
	}
	english, err := h.D.Catalog.GetProduct(h.Ctx, f.Product.ID, "en")
	if err != nil || english.Content == nil {
		t.Fatalf("en product name: %v", err)
	}
	untranslated := h.AddProduct(t, f, 700, true, 10) // no de name: the order falls back to the default locale's, never to the SKU
	plain, err := h.D.Catalog.GetProduct(h.Ctx, untranslated.ID, "en")
	if err != nil || plain.Content == nil {
		t.Fatalf("en name of the untranslated product: %v", err)
	}

	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	chID := f.Channel.ID.String()
	post := func(loc, query string) map[string]any {
		t.Helper()
		data, errs := h.gqlPostLocale(t, ts, chID, loc, query)
		if len(errs) > 0 {
			t.Fatalf("%s [%s]: %v", query, loc, errs)
		}
		return data
	}

	// The cart is filled in English
	cartID := gqlField(t, post("en", `mutation { createGuestCart { id } }`), "createGuestCart", "id")
	added := post("en", fmt.Sprintf(
		`mutation { addConfiguredToCart(input: {cartId: %q, sku: %q, quantity: 1, options: [{optionId: %q, valueIds: [%q]}]}) { %s } }`,
		cartID, f.Product.SKU, opt.ID, values[0].ID, lineNames))
	post("en", fmt.Sprintf(`mutation { addToCart(cartId: %q, sku: %q, quantity: 1) { id } }`, cartID, untranslated.SKU))
	if got := wireLines(t, added["addConfiguredToCart"])[f.Product.SKU]; got.name != english.Content.Name || got.optionTitle != "Mounting" {
		t.Errorf("a line added in en reads %+v, want the en name %q and the en option title", got, english.Content.Name)
	}
	stored, err := h.D.Cart.GetCart(h.Ctx, uuid.MustParse(cartID), nil)
	if err != nil {
		t.Fatalf("cart: %v", err)
	}
	for _, l := range stored.Lines {
		if l.ProductName == l.ProductSku {
			t.Errorf("the cart line for %s stores its SKU as its name", l.ProductSku)
		}
	}

	// Switching to German, the cart reads in German - the option picks included
	cartDE := wireLines(t, post("de", fmt.Sprintf(`{ cart(id: %q) { %s } }`, cartID, lineNames))["cart"])
	if got := cartDE[f.Product.SKU]; got.name != "Werkzeug DE" || got.optionTitle != "Montage" || got.valueLabel != "Mit Montage" {
		t.Errorf("the cart read in de = %+v, want the de name and option wording", got)
	}

	// Checked out and placed in German
	email := "names-" + uuid.NewString()[:8] + "@e2e.test"
	addr := `{firstName: "E2E", lastName: "Guest", street1: "1 Test Way", city: "Testville", postalCode: "12345", countryCode: "US"}`
	for _, step := range []string{
		fmt.Sprintf(`setCartDestination(cartId: %q, countryCode: "US", postalCode: "12345")`, cartID),
		fmt.Sprintf(`setCartShippingMethod(cartId: %q, carrierSlug: "builtin", code: "standard")`, cartID),
		fmt.Sprintf(`setCartDetails(cartId: %q, input: {email: %q, shippingAddress: %s, billingSameAsShipping: true})`, cartID, email, addr),
		fmt.Sprintf(`setCartPaymentMethod(cartId: %q, providerSlug: "cod")`, cartID),
	} {
		post("de", `mutation { `+step+` { id } }`)
	}
	placed := post("de", fmt.Sprintf(`mutation { placeOrder(cartId: %q, acceptTerms: true) { id %s } }`, cartID, lineNames))
	orderID := gqlField(t, placed, "placeOrder", "id")
	wantOrder := func(when string, got map[string]wireLine) {
		t.Helper()
		if l := got[f.Product.SKU]; l.name != "Werkzeug DE" || l.optionTitle != "Montage" || l.valueLabel != "Mit Montage" {
			t.Errorf("%s: the line reads %+v, want the de name and option wording the order was placed in", when, l)
		}
		if l := got[untranslated.SKU]; l.name != plain.Content.Name {
			t.Errorf("%s: a product with no de name reads %q, want the default locale's %q", when, l.name, plain.Content.Name)
		}
	}
	wantOrder("placeOrder", wireLines(t, placed["placeOrder"]))

	// The order is the record: it says the same read in English, and the rows hold it
	wantOrder("guestOrder in en", wireLines(t, post("en", fmt.Sprintf(`{ guestOrder(id: %q, email: %q) { %s } }`, orderID, email, lineNames))["guestOrder"]))
	for _, l := range h.OrderLines(t, uuid.MustParse(orderID)) {
		if l.ProductName == l.ProductSku || strings.HasPrefix(l.ProductName, "e2e-") {
			t.Errorf("order line for %s stored the name %q", l.ProductSku, l.ProductName)
		}
	}
	h.Settle(t)
}

// Scenario: a line an admin puts on an order is named in the order's language too - the customer's, not the dashboard's
func TestAdminLinesAreNamedInTheOrdersLanguage(t *testing.T) {
	h := newHarness(t)
	f := h.bilingualStore(t, 10, 2300)
	if _, err := h.D.Catalog.UpsertProductContent(h.Ctx, f.Product.ID, catalog.ProductContentInput{Locale: "de", Name: "Werkzeug DE"}); err != nil {
		t.Fatalf("de product name: %v", err)
	}
	extra := h.AddProduct(t, f, 700, true, 10)
	if _, err := h.D.Catalog.UpsertProductContent(h.Ctx, extra.ID, catalog.ProductContentInput{Locale: "de", Name: "Zubehör DE"}); err != nil {
		t.Fatalf("de name of the added product: %v", err)
	}
	background := h.Ctx
	h.Ctx = locale.WithLocale(background, "en") // the dashboard's language
	defer func() { h.Ctx = background }()

	d := h.newDraft(t, f, []order.CreateDraftLine{{ProductSku: f.Product.SKU, Quantity: 1}}, func(in *order.CreateDraftOrderInput) {
		in.Locale = "de"
	})
	if got := h.OrderLines(t, d.ID)[0].ProductName; got != "Werkzeug DE" {
		t.Errorf("a draft in de named its line %q", got)
	}

	h.Ctx = locale.WithLocale(background, "de")
	placed := h.PlaceGuestCOD(t, f, 1)
	h.Settle(t)
	h.Ctx = locale.WithLocale(background, "en")
	if _, err := h.D.Order.EditOrder(h.Ctx, order.EditOrderInput{
		OrderID: placed.ID,
		AddLine: []order.EditAddLine{{ProductSku: extra.SKU, Quantity: 1}},
	}); err != nil {
		t.Fatalf("EditOrder: %v", err)
	}
	for _, l := range h.OrderLines(t, placed.ID) {
		if want := map[string]string{f.Product.SKU: "Werkzeug DE", extra.SKU: "Zubehör DE"}[l.ProductSku]; l.ProductName != want {
			t.Errorf("line %s on an order placed in de is named %q, want %q", l.ProductSku, l.ProductName, want)
		}
	}
	h.Settle(t)
}
