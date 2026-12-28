package admin

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
)

// "EUR 3, USD 20" - the currencies in order, which is how the API returns them
func amounts(in []*model.PromotionCurrencyAmount) string {
	parts := make([]string, len(in))
	for i, a := range in {
		parts[i] = fmt.Sprintf("%s %d", a.Currency, a.Cents)
	}
	return strings.Join(parts, ", ")
}

// The analytics added a discount in dollars to one in euros and returned the sum with no currency. Money now comes back per
// currency - the order's - and a redemption whose order is gone, which has none, is in no figure
func TestPromotionMoneyByCurrency(t *testing.T) {
	s := newPromotionScopeFixture(t) // mine sells in USD, theirs in EUR
	s.redeem(s.onMine, s.mine, 100)
	s.redeem(s.glob, s.mine, 20)
	s.redeem(s.glob, s.theirs, 3)
	s.redeem(s.onTheirs, s.theirs, 4000)
	gone := s.redeem(s.glob, s.mine, 7777)
	if _, err := s.conn.Exec(`DELETE FROM orders WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}
	var orphans int
	if err := s.conn.QueryRow(`SELECT COUNT(*) FROM promotion_redemptions WHERE rule_id = $1 AND order_id IS NULL`, s.glob).Scan(&orphans); err != nil || orphans != 1 {
		t.Fatalf("the redemption of the deleted order: %d left without an order (%v), want 1", orphans, err)
	}

	// Both channels in scope and nothing else - an every-channel view would read other tests' orders too
	both := s.admin(adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view", ChannelID: &s.mine},
		adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view", ChannelID: &s.theirs})

	rule := func(ctx context.Context, channelID *string, id uuid.UUID) *model.PromotionRuleAnalytics {
		t.Helper()
		rows, err := s.q.PromotionAnalytics(ctx, nil, nil, channelID)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			if r.RuleID == id.String() {
				return r
			}
		}
		t.Fatalf("rule %s is not in the analytics", id)
		return nil
	}
	daily := func(ctx context.Context, ruleID *uuid.UUID, channelID *string) string {
		t.Helper()
		var rid *string
		if ruleID != nil {
			v := ruleID.String()
			rid = &v
		}
		points, err := s.q.PromotionAnalyticsDaily(ctx, nil, nil, rid, channelID)
		if err != nil {
			t.Fatal(err)
		}
		sum := map[string]int{}
		for _, p := range points {
			for _, a := range p.DiscountByCurrency {
				sum[a.Currency] += a.Cents
			}
		}
		var out []*model.PromotionCurrencyAmount
		for _, c := range []string{"EUR", "USD"} {
			if cents, ok := sum[c]; ok {
				out = append(out, &model.PromotionCurrencyAmount{Currency: c, Cents: cents})
			}
		}
		if len(out) != len(sum) {
			t.Errorf("the daily series holds a currency that is neither channel's: %v", sum)
		}
		return amounts(out)
	}

	t.Run("two channels in two currencies give two entries", func(t *testing.T) {
		totals, err := s.q.PromotionAnalyticsTotals(both, nil, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := amounts(totals.DiscountByCurrency); got != "EUR 4003, USD 120" {
			t.Errorf("totals: %q, want EUR 4003, USD 120", got)
		}
		glob := rule(both, nil, s.glob)
		if got := amounts(glob.DiscountByCurrency); got != "EUR 3, USD 20" {
			t.Errorf("the global rule's discount: %q, want EUR 3, USD 20", got)
		}
		if got := amounts(glob.OrderRevenueByCurrency); got != "EUR 10000, USD 10000" {
			t.Errorf("the global rule's order revenue: %q, want EUR 10000, USD 10000", got)
		}
		if got := amounts(rule(both, nil, s.onTheirs).DiscountByCurrency); got != "EUR 4000" {
			t.Errorf("the euro channel's rule: %q, want EUR 4000", got)
		}
		if got := daily(both, nil, nil); got != "EUR 4003, USD 120" {
			t.Errorf("the daily series adds up to %q, want EUR 4003, USD 120", got)
		}
		if got := daily(both, &s.glob, nil); got != "EUR 3, USD 20" {
			t.Errorf("the global rule's daily series adds up to %q, want EUR 3, USD 20", got)
		}
	})

	t.Run("one channel in scope gives one", func(t *testing.T) {
		totals, err := s.q.PromotionAnalyticsTotals(both, nil, nil, channelArg(s.mine))
		if err != nil {
			t.Fatal(err)
		}
		if got := amounts(totals.DiscountByCurrency); got != "USD 120" {
			t.Errorf("totals: %q, want USD 120", got)
		}
		glob := rule(both, channelArg(s.theirs), s.glob)
		if got := amounts(glob.DiscountByCurrency); got != "EUR 3" {
			t.Errorf("the global rule on the euro channel: %q, want EUR 3", got)
		}
		if got := amounts(glob.OrderRevenueByCurrency); got != "EUR 10000" {
			t.Errorf("the global rule's order revenue on the euro channel: %q, want EUR 10000", got)
		}
		if got := daily(both, nil, channelArg(s.mine)); got != "USD 120" {
			t.Errorf("the daily series adds up to %q, want USD 120", got)
		}
	})

	t.Run("a rule nobody redeemed has two empty lists, not a zero in some currency", func(t *testing.T) {
		var idle uuid.UUID
		if err := s.conn.QueryRow(`INSERT INTO promotion_rules (slug, name, channel_id, priority) VALUES ($1, $1, $2, -100000) RETURNING id`, "ps-"+uuid.NewString()[:8], s.mine).Scan(&idle); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = s.conn.Exec(`DELETE FROM promotion_rules WHERE id = $1`, idle) })
		row := rule(both, nil, idle)
		if row.DiscountByCurrency == nil || len(row.DiscountByCurrency) != 0 || row.OrderRevenueByCurrency == nil || len(row.OrderRevenueByCurrency) != 0 {
			t.Errorf("discount %q (nil: %v), revenue %q (nil: %v), want two empty lists", amounts(row.DiscountByCurrency), row.DiscountByCurrency == nil,
				amounts(row.OrderRevenueByCurrency), row.OrderRevenueByCurrency == nil)
		}
	})

	// The old single numbers are still there, and still what they were: every redemption, the orphan included, in no currency
	everywhere := s.admin(adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view"})
	if glob := rule(everywhere, nil, s.glob); glob.DiscountTotalCents != 20+3+7777 {
		t.Errorf("the deprecated discountTotalCents of the global rule = %d, want 7800 as before", glob.DiscountTotalCents)
	}
	if got := amounts(rule(everywhere, nil, s.glob).DiscountByCurrency); got != "EUR 3, USD 20" {
		t.Errorf("the global rule with every channel in view: %q, want EUR 3, USD 20 - the deleted order's 7777 in neither", got)
	}
}
