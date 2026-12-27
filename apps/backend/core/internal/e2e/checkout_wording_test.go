package e2e

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/checkouttext"
	"github.com/skeletg/skelet/apps/backend/core/internal/delivery"
)

// Scenario: a channel that sells in two languages words its checkout in both. The delivery option, the shipping method and the payment method each had one name per channel, so a German shopper chose between English names - and the order kept them
func TestCheckoutIsWordedInTheShoppersLanguage(t *testing.T) {
	h := newHarness(t)
	f := h.bilingualStore(t, 10, 2300)
	h.addFlatShipping(t, f, 500, 0)
	chID := f.Channel.ID

	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	post := func(loc, query string) map[string]any {
		t.Helper()
		data, errs := h.gqlPostLocale(t, ts, chID.String(), loc, query)
		if len(errs) > 0 {
			t.Fatalf("%s [%s]: %v", query, loc, errs)
		}
		return data
	}
	cartID := gqlField(t, post("en", `mutation { createGuestCart { id } }`), "createGuestCart", "id")
	post("en", fmt.Sprintf(`mutation { addToCart(cartId: %q, sku: %q, quantity: 1) { id } }`, cartID, f.Product.SKU))
	post("en", fmt.Sprintf(`mutation { setCartDestination(cartId: %q, countryCode: "US", postalCode: "12345") { id } }`, cartID))

	// The door-delivery choice as the checkout offers it in a locale
	choice := func(loc string) map[string]any {
		t.Helper()
		data := post(loc, fmt.Sprintf(`{ cart(id: %q) { checkout { deliveryGroups { choices { kind optionName description methodName } } } } }`, cartID))
		groups, _ := data["cart"].(map[string]any)["checkout"].(map[string]any)["deliveryGroups"].([]any)
		for _, g := range groups {
			choices, _ := g.(map[string]any)["choices"].([]any)
			for _, c := range choices {
				if m, _ := c.(map[string]any); m["kind"] == delivery.KindShipToAddress {
					return m
				}
			}
		}
		t.Fatalf("no door delivery offered in %s: %v", loc, data)
		return nil
	}

	// Until the merchant saves an option the channel offers core's defaults, and nobody could have translated those - core words them
	if got := choice("de")["optionName"]; got != "Lieferung" {
		t.Errorf("the default delivery option reads %q in de, want Lieferung", got)
	}
	if got := choice("en")["optionName"]; got != "Delivery" {
		t.Errorf("the default delivery option reads %q in en, want Delivery", got)
	}

	// The merchant's own option, method and payment method, each given a German name
	opt, err := h.D.Delivery.CreateOption(h.Ctx, chID, delivery.SaveOptionInput{Kind: delivery.KindShipToAddress, Name: "Home delivery", Description: "To your door", Enabled: true})
	if err != nil {
		t.Fatalf("create option: %v", err)
	}
	zones, err := h.D.Shipping.Repo().ListZonesByChannel(h.Ctx, chID)
	if err != nil || len(zones) != 1 {
		t.Fatalf("zones: %v (%d)", err, len(zones))
	}
	methods, err := h.D.Shipping.Repo().ListMethodsByZone(h.Ctx, zones[0].ID)
	if err != nil || len(methods) != 1 {
		t.Fatalf("methods: %v (%d)", err, len(methods))
	}
	codID, err := h.D.CheckoutText.PaymentMethodID(h.Ctx, chID, "cod")
	if err != nil {
		t.Fatalf("cod row: %v", err)
	}
	const payDE = "Bitte halten Sie den Betrag passend bereit."
	for _, save := range []struct {
		subject checkouttext.Subject
		id      uuid.UUID
		text    checkouttext.Text
	}{
		{checkouttext.DeliveryOption, opt.ID, checkouttext.Text{Locale: "de", Name: "Lieferung nach Hause"}}, // no description: the option's own stands
		{checkouttext.ShippingMethod, methods[0].ID, checkouttext.Text{Locale: "DE", Name: "Standardversand"}},
		{checkouttext.PaymentMethod, codID, checkouttext.Text{Locale: "de", Name: "Nachnahme", Detail: payDE}},
	} {
		if _, err := h.D.CheckoutText.Save(h.Ctx, save.subject, save.id, []checkouttext.Text{save.text}); err != nil {
			t.Fatalf("save %s translation: %v", save.subject, err)
		}
	}
	if _, err := h.D.CheckoutText.Save(h.Ctx, checkouttext.DeliveryOption, opt.ID, []checkouttext.Text{{Locale: "xx", Name: "Nope"}}); err == nil {
		t.Error("a translation in a locale the install doesn't have was saved")
	}
	if got, _ := h.D.CheckoutText.Translations(h.Ctx, checkouttext.DeliveryOption, opt.ID); len(got) != 1 || got[0].Locale != "de" {
		t.Errorf("a refused save changed the option's translations: %+v", got)
	}

	if got := choice("de"); got["optionName"] != "Lieferung nach Hause" || got["description"] != "To your door" || got["methodName"] != "Standardversand" {
		t.Errorf("the choice in de reads %v, want the de option and method names over the option's own description", got)
	}
	if got := choice("en"); got["optionName"] != "Home delivery" || got["methodName"] != "Standard" {
		t.Errorf("the choice in en reads %v, want the names on the rows", got)
	}

	cod := func(loc string) map[string]any {
		t.Helper()
		list, _ := post(loc, `{ paymentMethods(countryCode: "US") { providerSlug displayName instructions } }`)["paymentMethods"].([]any)
		for _, m := range list {
			if pm, _ := m.(map[string]any); pm["providerSlug"] == "cod" {
				return pm
			}
		}
		t.Fatalf("cod is not offered in %s: %v", loc, list)
		return nil
	}
	if got := cod("de"); got["displayName"] != "Nachnahme" || got["instructions"] != payDE {
		t.Errorf("cod in de reads %v", got)
	}
	if got := cod("en"); got["displayName"] == "Nachnahme" || got["instructions"] == payDE || got["instructions"] == "" {
		t.Errorf("cod in en reads %v, want the channel's own label and instructions", got)
	}

	// Placed in German, the order keeps the names the shopper chose between
	email := "wording-" + uuid.NewString()[:8] + "@e2e.test"
	addr := `{firstName: "E2E", lastName: "Guest", street1: "1 Test Way", city: "Testville", postalCode: "12345", countryCode: "US"}`
	for _, step := range []string{
		fmt.Sprintf(`setCartShippingMethod(cartId: %q, carrierSlug: "builtin", code: "standard")`, cartID),
		fmt.Sprintf(`setCartDetails(cartId: %q, input: {email: %q, shippingAddress: %s, billingSameAsShipping: true})`, cartID, email, addr),
		fmt.Sprintf(`setCartPaymentMethod(cartId: %q, providerSlug: "cod")`, cartID),
	} {
		post("de", `mutation { `+step+` { id } }`)
	}
	orderID := gqlField(t, post("de", fmt.Sprintf(`mutation { placeOrder(cartId: %q, acceptTerms: true) { id } }`, cartID)), "placeOrder", "id")
	ships, err := h.D.Queries.ListOrderShipments(h.Ctx, uuid.MustParse(orderID))
	if err != nil || len(ships) != 1 {
		t.Fatalf("shipments: %v (%d)", err, len(ships))
	}
	if ships[0].DeliveryOptionName != "Lieferung nach Hause" || ships[0].MethodName != "Standardversand" {
		t.Errorf("the order's package is named %q / %q, want the de names it was chosen under", ships[0].DeliveryOptionName, ships[0].MethodName)
	}

	// The unpaid order tells its reader how to pay in the reader's language
	howToPay := func(loc string) any {
		t.Helper()
		data := post(loc, fmt.Sprintf(`{ guestOrder(id: %q, email: %q) { paymentInstructions } }`, orderID, email))
		return data["guestOrder"].(map[string]any)["paymentInstructions"]
	}
	if got := howToPay("de"); got != payDE {
		t.Errorf("the order's payment instructions in de = %v", got)
	}
	if got := howToPay("en"); got == payDE || got == nil {
		t.Errorf("the order's payment instructions in en = %v, want the channel's own", got)
	}
	h.Settle(t)
}
