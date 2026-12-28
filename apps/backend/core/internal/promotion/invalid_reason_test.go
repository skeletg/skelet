package promotion_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// Why an applied code stopped discounting reaches the storefront as a code it can word in the page's language. Core wrote an
// English sentence, and a German cart printed it inside a German one
func TestInvalidReasonCodes(t *testing.T) {
	past := time.Now().Add(-time.Hour)
	one := int32(1)
	for _, c := range []struct {
		name     string
		rule     func(*promotion.Rule)
		code     func(*promotion.Code)
		gone     bool // the rule no longer exists
		above    bool // the cart is under the rule's minimum spend
		want     string
		sentence string
		terminal bool
	}{
		{name: "the rule was switched off", rule: func(r *promotion.Rule) { r.IsActive = false },
			want: promotion.InvalidUnavailable, sentence: "no longer available", terminal: true},
		{name: "the rule was deleted", gone: true,
			want: promotion.InvalidUnavailable, sentence: "no longer available", terminal: true},
		{name: "the code was switched off", code: func(c *promotion.Code) { c.IsActive = false },
			want: promotion.InvalidUnavailable, sentence: "no longer available", terminal: true},
		{name: "the rule ended", rule: func(r *promotion.Rule) { r.ValidTo = &past },
			want: promotion.InvalidExpired, sentence: "expired", terminal: true},
		{name: "the code ended", code: func(c *promotion.Code) { c.ValidTo = &past },
			want: promotion.InvalidExpired, sentence: "expired", terminal: true},
		{name: "the rule is used up", rule: func(r *promotion.Rule) { r.MaxUses, r.UsedCount = &one, 1 },
			want: promotion.InvalidUsageLimitReached, sentence: "usage limit reached", terminal: true},
		{name: "the code is used up", code: func(c *promotion.Code) { c.MaxUses, c.UsedCount = &one, 1 },
			want: promotion.InvalidUsageLimitReached, sentence: "usage limit reached", terminal: true},
		{name: "the code is someone else's", code: func(c *promotion.Code) { c.RestrictedToEmail = "vip@example.com" },
			want: promotion.InvalidEmailRestricted, sentence: "reserved for a different email address"},
		{name: "the cart stopped qualifying", above: true,
			want: promotion.InvalidNotQualifying, sentence: "cart no longer qualifies"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := newFakeRepo()
			ruleID, codeID, cartID := uuid.New(), uuid.New(), uuid.New()
			rule := promotion.Rule{ID: ruleID, Slug: "save10", Name: "Save 10", RequiresCode: true, IsActive: true}
			if c.rule != nil {
				c.rule(&rule)
			}
			if !c.gone {
				repo.rules = []promotion.Rule{rule}
			}
			repo.actions[ruleID] = []promotion.Action{{ID: uuid.New(), RuleID: ruleID, Type: "core.fixed_off_subtotal", Params: json.RawMessage(`{"cents": 1000}`)}}
			if c.above {
				repo.conditions[ruleID] = []promotion.Condition{{ID: uuid.New(), RuleID: ruleID, Type: "core.cart_subtotal_range", Params: json.RawMessage(`{"min_cents": 10000}`)}}
			}
			code := promotion.Code{ID: codeID, RuleID: ruleID, Code: "SAVE10", IsActive: true}
			if c.code != nil {
				c.code(&code)
			}
			repo.codes["SAVE10"] = code
			repo.applied[cartID] = []promotion.AppliedCodeRecord{{CartID: cartID, RuleID: ruleID, CodeID: &codeID, CodeText: "SAVE10"}}

			svc := promotion.NewService(repo)
			res, err := svc.EvaluateCart(context.Background(), promotion.CartEvalInput{
				CartID: cartID, SubtotalCents: 5000, Lines: []promotion.CartLineView{{LineID: uuid.New(), UnitPriceCents: 5000, Quantity: 1}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := res.ManuallyApplied[0].InvalidatedCode; got != c.want {
				t.Errorf("the cart's code is marked %q, want %q", got, c.want)
			}
			// What lasts is stored as the code; what the shopper can still mend is worked out again on the next read
			stored, persisted := repo.invalidated[ruleID]
			if persisted != c.terminal || (c.terminal && stored != c.want) {
				t.Errorf("stored %q (stored at all: %v), want %q (stored at all: %v)", stored, persisted, c.want, c.terminal)
			}
			if c.gone {
				return // a rule that is gone has no row to summarise
			}
			summary := svc.BuildAppliedSummary(context.Background(), res, "")
			if len(summary) != 1 {
				t.Fatalf("%d summary rows, want the invalidated code's", len(summary))
			}
			if summary[0].InvalidatedCode != c.want || summary[0].InvalidatedReason != c.sentence {
				t.Errorf("the summary says %q / %q, want %q / %q", summary[0].InvalidatedCode, summary[0].InvalidatedReason, c.want, c.sentence)
			}
		})
	}

	// A cart row written before the codes holds the sentence. It reads as the code the sentence stood for
	for stored, want := range map[string]string{
		"":                                       "",
		"no longer available":                    promotion.InvalidUnavailable,
		"expired":                                promotion.InvalidExpired,
		"usage limit reached":                    promotion.InvalidUsageLimitReached,
		"reserved for a different email address": promotion.InvalidEmailRestricted,
		"cart no longer qualifies":               promotion.InvalidNotQualifying,
		"USAGE_LIMIT_REACHED":                    promotion.InvalidUsageLimitReached,
		"something an older build wrote":         promotion.InvalidUnavailable,
	} {
		if got := promotion.InvalidCodeOf(stored); got != want {
			t.Errorf("a stored %q reads as %q, want %q", stored, got, want)
		}
	}
	for _, code := range []string{promotion.InvalidUnavailable, promotion.InvalidExpired, promotion.InvalidUsageLimitReached, promotion.InvalidEmailRestricted, promotion.InvalidNotQualifying} {
		if promotion.InvalidCodeOf(promotion.InvalidReasonText(code)) != code {
			t.Errorf("%s's sentence %q doesn't read back as the code", code, promotion.InvalidReasonText(code))
		}
	}
}
