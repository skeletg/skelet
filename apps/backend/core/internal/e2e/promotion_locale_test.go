package e2e

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// Scenario: a promotion's wording follows the page's language everywhere a shopper reads it - the cart, the badge on a product and the
// list of offers - and a language with no wording of its own reads down one ladder: its base language, the channel's default, then
// the rule's own label. The cart showed the rule's label whatever the language, and "de-at" never read the "de" wording
func TestPromotionLabelFollowsTheLocale(t *testing.T) {
	h := newHarness(t)
	h.EnsureLocale(t, "de")
	h.EnsureLocale(t, "de-at")
	f := h.NewStoreOpt(t, 10, 5000, func(in *channel.CreateChannelInput) {
		in.DefaultLocale = "en"
		in.Locales = []string{"en", "de", "de-at"}
	})
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	chID := f.Channel.ID.String()
	suffix := uuid.NewString()[:8]

	// Three automatic rules, each with a pill so it badges, each taking money off so it shows in the cart
	rule := func(name, publicLabel string, cents int, content map[string][2]string) string {
		slug := "loc-" + name + "-" + suffix
		r := h.newRule(t, promotion.CreateRuleInput{
			Rule:    promotion.Rule{Slug: slug, Name: name, PublicLabel: publicLabel, ChannelID: &f.Channel.ID, IsActive: true, PillText: "Deal"},
			Actions: []promotion.Action{{Type: "core.fixed_off_subtotal", Params: json.RawMessage(fmt.Sprintf(`{"cents":%d}`, cents))}},
		})
		for loc, c := range content {
			if _, err := h.D.Promotion.UpsertRuleContent(h.Ctx, r.ID, loc, c[0], c[1]); err != nil {
				t.Fatalf("translate %s into %s: %v", name, loc, err)
			}
		}
		return slug
	}
	translated := rule("translated", "Summer sale", 100, map[string][2]string{
		"de": {"Sommerschluss", "Solange der Vorrat reicht"},
		"en": {"Summer sale (en)", "While stocks last"},
	})
	defaultOnly := rule("default-only", "Clearance", 200, map[string][2]string{"en": {"Clearance (en)", "Ends Sunday"}})
	untranslated := rule("untranslated", "Members deal", 300, nil)

	data, errs := h.gqlPost(t, ts, chID, `mutation { createGuestCart { id } }`)
	if len(errs) > 0 {
		t.Fatalf("createGuestCart: %v", errs)
	}
	cartID := gqlField(t, data, "createGuestCart", "id")
	if _, errs := h.gqlPost(t, ts, chID, fmt.Sprintf(`mutation { addToCart(cartId: %q, sku: %q, quantity: 1) { id } }`, cartID, f.Product.SKU)); len(errs) > 0 {
		t.Fatalf("addToCart: %v", errs)
	}

	type wording struct{ label, terms string }
	// What one page in one language reads, by where it reads it: rule name in the cart, rule slug on the badge, and the offers in order
	read := func(loc string) (cart, badge map[string]string, offers []wording) {
		t.Helper()
		data, errs := h.gqlPost(t, ts, chID, fmt.Sprintf(`{
			cart(id: %q) { appliedCodes { ruleName publicLabel } }
			product(id: %q) { promotionalDisplays { ruleSlug publicLabel } }
			storePromotions { label terms }
		}`, cartID, f.Product.ID), map[string]string{"Locale": loc})
		if len(errs) > 0 {
			t.Fatalf("%s page: %v", loc, errs)
		}
		cart, badge = map[string]string{}, map[string]string{}
		for _, a := range data["cart"].(map[string]any)["appliedCodes"].([]any) {
			row := a.(map[string]any)
			cart[row["ruleName"].(string)] = row["publicLabel"].(string)
		}
		for _, d := range data["product"].(map[string]any)["promotionalDisplays"].([]any) {
			row := d.(map[string]any)
			badge[row["ruleSlug"].(string)] = row["publicLabel"].(string)
		}
		for _, p := range data["storePromotions"].([]any) {
			row := p.(map[string]any)
			offers = append(offers, wording{row["label"].(string), row["terms"].(string)})
		}
		return cart, badge, offers
	}

	for _, c := range []struct {
		locale                                string
		translated, defaultOnly, untranslated wording
	}{
		{"en", wording{"Summer sale (en)", "While stocks last"}, wording{"Clearance (en)", "Ends Sunday"}, wording{"Members deal", ""}},
		{"de", wording{"Sommerschluss", "Solange der Vorrat reicht"}, wording{"Clearance (en)", "Ends Sunday"}, wording{"Members deal", ""}},
		// Austrian German has no wording of its own, so it reads German's - not the English the channel defaults to
		{"de-at", wording{"Sommerschluss", "Solange der Vorrat reicht"}, wording{"Clearance (en)", "Ends Sunday"}, wording{"Members deal", ""}},
	} {
		cart, badge, offers := read(c.locale)
		for _, w := range []struct {
			name, slug string
			want       wording
		}{
			{"translated", translated, c.translated},
			{"default-only", defaultOnly, c.defaultOnly},
			{"untranslated", untranslated, c.untranslated},
		} {
			if got := cart[w.name]; got != w.want.label {
				t.Errorf("%s cart, %s rule: label %q, want %q", c.locale, w.name, got, w.want.label)
			}
			if got := badge[w.slug]; got != w.want.label {
				t.Errorf("%s badge, %s rule: label %q, want %q", c.locale, w.name, got, w.want.label)
			}
			if !slices.Contains(offers, w.want) {
				t.Errorf("%s offers, %s rule: %+v is not among %+v", c.locale, w.name, w.want, offers)
			}
		}
	}
}
