package admin

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// Two channels of their own - one selling in dollars, one in euros - with a rule on each, a global rule, and the admins who read them
type promotionScopeFixture struct {
	t                      *testing.T
	conn                   *sql.DB
	f                      escalationFixture
	q                      *queryResolver
	m                      *mutationResolver
	mine, theirs           uuid.UUID
	onMine, onTheirs, glob uuid.UUID
}

func newPromotionScopeFixture(t *testing.T) promotionScopeFixture {
	t.Helper()
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	queries := db.New(conn)
	svc := promotion.NewService(promotion.NewRepository(queries))
	svc.SetTx(txrunner.New(conn))
	res := &Resolver{AdminSvc: f.svc, PromotionSvc: svc, ChannelSvc: channel.NewService(channel.NewRepository(queries, txrunner.New(conn)))}
	s := promotionScopeFixture{t: t, conn: conn, f: f, q: &queryResolver{res}, m: &mutationResolver{res}}
	newChannel := func(currency string) uuid.UUID {
		var id uuid.UUID
		if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code) VALUES ($1, $1, $2) RETURNING id`, "ps-"+uuid.NewString()[:8], currency).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM channels WHERE id = $1`, id) })
		return id
	}
	// Sorted ahead of every other test's rules, so a page of the list holds them
	rule := func(ch *uuid.UUID) uuid.UUID {
		var id uuid.UUID
		if err := conn.QueryRow(`INSERT INTO promotion_rules (slug, name, channel_id, priority) VALUES ($1, $1, $2, -100000) RETURNING id`, "ps-"+uuid.NewString()[:8], ch).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM promotion_rules WHERE id = $1`, id) })
		return id
	}
	s.mine, s.theirs = newChannel("USD"), newChannel("EUR")
	s.onMine, s.onTheirs, s.glob = rule(&s.mine), rule(&s.theirs), rule(nil)
	return s
}

func (s promotionScopeFixture) admin(scopes ...adminpkg.RolePermissionScopeInput) context.Context {
	s.t.Helper()
	_, ctx := s.f.admin(s.t, s.f.role(s.t, scopes...))
	return ctx
}

// An order of 100.00 on the channel, in the channel's currency, that the rule took cents off
func (s promotionScopeFixture) redeem(rule, ch uuid.UUID, cents int) uuid.UUID {
	s.t.Helper()
	var orderID uuid.UUID
	if err := s.conn.QueryRow(`INSERT INTO orders (channel_id, currency_code, email, total_amount)
		SELECT id, currency_code, 'a@example.test', 10000 FROM channels WHERE id = $1 RETURNING id`, ch).Scan(&orderID); err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _, _ = s.conn.Exec(`DELETE FROM orders WHERE id = $1`, orderID) })
	if _, err := s.conn.Exec(`INSERT INTO promotion_redemptions (rule_id, order_id, discount_cents) VALUES ($1, $2, $3)`, rule, orderID, cents); err != nil {
		s.t.Fatal(err)
	}
	return orderID
}

func channelArg(id uuid.UUID) *string {
	v := id.String()
	return &v
}

// The promotions list ignored the channel in view and hid global rules from a channel admin, who then could not see why a cart on
// their channel was discounted. It follows the channel now - the argument, else the header - and shows the global rules to anyone
// who may view some channel's promotions, marked as not theirs to change
func TestPromotionRulesScope(t *testing.T) {
	s := newPromotionScopeFixture(t)
	viewMine := s.admin(adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view", ChannelID: &s.mine})
	manageMine := s.admin(adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view", ChannelID: &s.mine},
		adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.manage", ChannelID: &s.mine})
	everywhere := s.admin(adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view"}, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.manage"})
	nobody := s.admin(adminpkg.RolePermissionScopeInput{PermissionSlug: "orders.view"})

	// The fixture's rules a list holds, and whether each may be managed
	list := func(ctx context.Context, channelID *string) (map[uuid.UUID]bool, *model.PromotionRuleList, error) {
		limit := int32(200)
		got, err := s.q.PromotionRules(ctx, &limit, nil, channelID)
		if err != nil {
			return nil, nil, err
		}
		seen := map[uuid.UUID]bool{}
		for _, r := range got.Items {
			if id := uuid.MustParse(r.ID); id == s.onMine || id == s.onTheirs || id == s.glob {
				seen[id] = r.CanManage
			}
		}
		return seen, got, nil
	}
	same := func(a, b map[uuid.UUID]bool) bool {
		if len(a) != len(b) {
			return false
		}
		for k, v := range a {
			if got, ok := b[k]; !ok || got != v {
				return false
			}
		}
		return true
	}

	for _, c := range []struct {
		name    string
		ctx     context.Context
		channel *string
		want    map[uuid.UUID]bool // rule -> canManage
	}{
		{"a channel admin with no channel in view: their rules and the global ones", viewMine, nil, map[uuid.UUID]bool{s.onMine: false, s.glob: false}},
		{"the same, able to manage their channel", manageMine, nil, map[uuid.UUID]bool{s.onMine: true, s.glob: false}},
		{"a channel in view", manageMine, channelArg(s.mine), map[uuid.UUID]bool{s.onMine: true, s.glob: false}},
		{"a global admin with no channel in view: everything", everywhere, nil, map[uuid.UUID]bool{s.onMine: true, s.onTheirs: true, s.glob: true}},
		{"a global admin with a channel in view: that channel and the global rules", everywhere, channelArg(s.theirs), map[uuid.UUID]bool{s.onTheirs: true, s.glob: true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, _, err := list(c.ctx, c.channel)
			if err != nil {
				t.Fatal(err)
			}
			if !same(got, c.want) {
				t.Errorf("the list holds %v, want %v (rule -> canManage)", got, c.want)
			}
		})
	}

	// The header's channel is the scope when no argument names one, and the argument wins over it
	onTheirHeader := channel.WithChannel(everywhere, &channel.Channel{ID: s.theirs})
	if got, _, err := list(onTheirHeader, nil); err != nil || !same(got, map[uuid.UUID]bool{s.onTheirs: true, s.glob: true}) {
		t.Errorf("with the header on a channel the list holds %v (%v), want that channel's rule and the global one", got, err)
	}
	if got, _, err := list(onTheirHeader, channelArg(s.mine)); err != nil || !same(got, map[uuid.UUID]bool{s.onMine: true, s.glob: true}) {
		t.Errorf("an argument over the header: the list holds %v (%v), want the argument's channel", got, err)
	}

	// A channel the caller may not view is refused, not emptied
	for name, try := range map[string]func() error{
		"another channel by argument": func() error { _, _, err := list(viewMine, channelArg(s.theirs)); return err },
		"another channel by header": func() error {
			_, _, err := list(channel.WithChannel(viewMine, &channel.Channel{ID: s.theirs}), nil)
			return err
		},
		"no promotions permission at all": func() error { _, _, err := list(nobody, nil); return err },
	} {
		if err := try(); !errors.Is(err, auth.ErrForbidden) {
			t.Errorf("%s: err = %v, want forbidden", name, err)
		}
	}

	// Paged in SQL: the total counts what the caller may see, and a page of one is one of theirs
	one := int32(1)
	page, err := s.q.PromotionRules(viewMine, &one, nil, channelArg(s.mine))
	if err != nil {
		t.Fatal(err)
	}
	_, whole, err := list(viewMine, channelArg(s.mine))
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.TotalCount != whole.TotalCount || int(whole.TotalCount) != len(whole.Items) {
		t.Errorf("a page of one: %d items of %d; the whole list: %d items of %d", len(page.Items), page.TotalCount, len(whole.Items), whole.TotalCount)
	}
	if slices.ContainsFunc(whole.Items, func(r *model.PromotionRule) bool { return r.ChannelID != nil && *r.ChannelID != s.mine.String() }) {
		t.Error("a channel admin's list holds another channel's rule")
	}

	// One rule: a channel admin opens their own and the global ones, never another channel's
	for _, c := range []struct {
		name      string
		ctx       context.Context
		rule      uuid.UUID
		allowed   bool
		canManage bool
	}{
		{"their own rule, view only", viewMine, s.onMine, true, false},
		{"their own rule, able to manage", manageMine, s.onMine, true, true},
		{"a global rule", manageMine, s.glob, true, false},
		{"another channel's rule", manageMine, s.onTheirs, false, false},
		{"a global rule, for a global admin", everywhere, s.glob, true, true},
		{"a global rule, with no promotions permission", nobody, s.glob, false, false},
	} {
		got, err := s.q.PromotionRule(c.ctx, c.rule.String())
		switch {
		case !c.allowed:
			if !errors.Is(err, auth.ErrForbidden) {
				t.Errorf("%s: err = %v, want forbidden", c.name, err)
			}
		case err != nil:
			t.Errorf("%s: %v", c.name, err)
		case got.CanManage != c.canManage:
			t.Errorf("%s: canManage = %v, want %v", c.name, got.CanManage, c.canManage)
		}
	}

	// Seeing a global rule is not being able to change it, and a move still takes both channels
	renamed := "renamed"
	if _, err := s.m.UpdatePromotionRule(manageMine, model.UpdatePromotionRuleInput{ID: s.glob.String(), Name: &renamed}); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("a channel admin editing a global rule: err = %v, want forbidden", err)
	}
	if _, err := s.m.DeletePromotionRule(manageMine, s.glob.String()); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("a channel admin deleting a global rule: err = %v, want forbidden", err)
	}
	if _, err := s.m.UpdatePromotionRule(manageMine, model.UpdatePromotionRuleInput{ID: s.onMine.String(), ChannelID: channelArg(s.theirs)}); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("moving a rule to a channel the admin cannot manage: err = %v, want forbidden", err)
	}
	if got, err := s.m.UpdatePromotionRule(everywhere, model.UpdatePromotionRuleInput{ID: s.onMine.String(), ChannelID: channelArg(s.theirs)}); err != nil || got.ChannelID == nil || *got.ChannelID != s.theirs.String() {
		t.Errorf("a move by an admin who manages both channels: %v", err)
	}
}

// The analytics take the same scope as the list: a channel's rules and the global ones, counting that channel's orders only
func TestPromotionAnalyticsScope(t *testing.T) {
	s := newPromotionScopeFixture(t)
	s.redeem(s.onMine, s.mine, 100)
	s.redeem(s.glob, s.mine, 20)
	s.redeem(s.glob, s.theirs, 3)
	s.redeem(s.onTheirs, s.theirs, 4000)

	viewMine := s.admin(adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view", ChannelID: &s.mine})
	everywhere := s.admin(adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view"})

	// What the fixture's three rules took off, per rule - other tests' rules share the tables
	byRule := func(ctx context.Context, channelID *string) (map[uuid.UUID]int, error) {
		rows, err := s.q.PromotionAnalytics(ctx, nil, nil, channelID)
		if err != nil {
			return nil, err
		}
		out := map[uuid.UUID]int{}
		for _, r := range rows {
			if id := uuid.MustParse(r.RuleID); id == s.onMine || id == s.onTheirs || id == s.glob {
				out[id] = r.DiscountTotalCents
			}
		}
		return out, nil
	}
	for _, c := range []struct {
		name    string
		ctx     context.Context
		channel *string
		want    map[uuid.UUID]int
	}{
		{"a channel admin: their rule and the global one, on their channel's orders", viewMine, nil, map[uuid.UUID]int{s.onMine: 100, s.glob: 20}},
		{"a global admin with their channel in view: the same", everywhere, channelArg(s.mine), map[uuid.UUID]int{s.onMine: 100, s.glob: 20}},
		{"a global admin with the other channel in view", everywhere, channelArg(s.theirs), map[uuid.UUID]int{s.onTheirs: 4000, s.glob: 3}},
		{"a global admin with no channel in view: every order", everywhere, nil, map[uuid.UUID]int{s.onMine: 100, s.onTheirs: 4000, s.glob: 23}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := byRule(c.ctx, c.channel)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(c.want) {
				t.Fatalf("per rule: %v, want %v", got, c.want)
			}
			for id, cents := range c.want {
				if got[id] != cents {
					t.Errorf("per rule: %v, want %v", got, c.want)
				}
			}
		})
	}

	// The totals and the daily series are the same orders. Only this fixture has orders on its two channels
	totals, err := s.q.PromotionAnalyticsTotals(everywhere, nil, nil, channelArg(s.mine))
	if err != nil || totals.RedemptionCount != 2 || totals.DiscountTotalCents != 120 {
		t.Errorf("totals on the channel: %+v (%v), want 2 redemptions and 120", totals, err)
	}
	totals, err = s.q.PromotionAnalyticsTotals(viewMine, nil, nil, nil)
	if err != nil || totals.RedemptionCount != 2 || totals.DiscountTotalCents != 120 {
		t.Errorf("a channel admin's totals: %+v (%v), want 2 redemptions and 120", totals, err)
	}
	daily, err := s.q.PromotionAnalyticsDaily(everywhere, nil, nil, nil, channelArg(s.theirs))
	if err != nil {
		t.Fatal(err)
	}
	var count int32
	var cents int
	for _, d := range daily {
		count += d.RedemptionCount
		cents += d.DiscountTotalCents
	}
	if count != 2 || cents != 4003 {
		t.Errorf("the daily series on the other channel adds up to %d redemptions and %d, want 2 and 4003", count, cents)
	}

	// A channel the caller may not view is refused on all three
	for name, try := range map[string]func() error{
		"per rule": func() error { _, err := s.q.PromotionAnalytics(viewMine, nil, nil, channelArg(s.theirs)); return err },
		"totals": func() error {
			_, err := s.q.PromotionAnalyticsTotals(viewMine, nil, nil, channelArg(s.theirs))
			return err
		},
		"daily": func() error {
			_, err := s.q.PromotionAnalyticsDaily(viewMine, nil, nil, nil, channelArg(s.theirs))
			return err
		},
	} {
		if err := try(); !errors.Is(err, auth.ErrForbidden) {
			t.Errorf("%s for a channel the admin may not view: err = %v, want forbidden", name, err)
		}
	}
}
