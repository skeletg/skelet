package e2e

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// Scenario: a rule's translation is kept under a locale the install has, in the one spelling the storefront asks in - "DE" was
// stored as typed and never read for a German page, and a locale nobody registered was stored without a word
func TestPromotionTranslationLocale(t *testing.T) {
	h := newHarness(t)
	h.EnsureLocale(t, "de")
	rule := h.newRule(t, promotion.CreateRuleInput{Rule: promotion.Rule{Slug: "tr-" + uuid.NewString()[:8], Name: "Translated", PublicLabel: "Summer sale", IsActive: true}})

	if _, err := h.D.Promotion.UpsertRuleContent(h.Ctx, promotion.RuleContentInput{RuleID: rule.ID, Locale: "xx-nope", Label: "nope"}); !errors.Is(err, locale.ErrLocaleNotFound) {
		t.Errorf("a translation for an unregistered locale: err = %v, want ErrLocaleNotFound", err)
	}

	row, err := h.D.Promotion.UpsertRuleContent(h.Ctx, promotion.RuleContentInput{RuleID: rule.ID, Locale: " DE ", Label: "Sommerschluss"})
	if err != nil {
		t.Fatalf("write DE: %v", err)
	}
	if row.Locale != "de" {
		t.Errorf("DE was stored as %q, want de", row.Locale)
	}
	// Another spelling is the same row, not a second one beside it
	if _, err := h.D.Promotion.UpsertRuleContent(h.Ctx, promotion.RuleContentInput{RuleID: rule.ID, Locale: "De", Label: "Sommerschlussverkauf"}); err != nil {
		t.Fatalf("write De: %v", err)
	}
	rows, err := h.D.Promotion.ListRuleContents(h.Ctx, rule.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Locale != "de" || rows[0].Label != "Sommerschlussverkauf" {
		t.Fatalf("stored translations = %+v, want one de row holding the later wording", rows)
	}

	if err := h.D.Promotion.DeleteRuleContent(h.Ctx, rule.ID, "DE"); err != nil {
		t.Fatalf("delete DE: %v", err)
	}
	if rows, _ = h.D.Promotion.ListRuleContents(h.Ctx, rule.ID); len(rows) != 0 {
		t.Errorf("%d translations left after deleting DE, want none", len(rows))
	}
}
