package admin

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion/actions"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion/conditions"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// "10 off" on a rule every channel runs was 10 dollars, 10 euros and 10 forints. A rule holding an amount has to belong to a
// channel now - and one written before the check keeps running and can still be paused, renamed or moved, but not changed in
// what it does while it stays global
func TestAmountNeedsChannel(t *testing.T) {
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	ctx := context.Background()
	actions.Register(promotion.DefaultRegistry)
	conditions.Register(promotion.DefaultRegistry)
	repo := promotion.NewRepository(db.New(conn))
	svc := promotion.NewService(repo)
	svc.SetTx(txrunner.New(conn))
	res := &Resolver{AdminSvc: f.svc, PromotionSvc: svc}
	m, q := &mutationResolver{res}, &queryResolver{res}
	_, admin := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.manage"}),
		f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view"}))
	var channelID uuid.UUID
	if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code) VALUES ($1, 'amounts', 'USD') RETURNING id`, "amt-"+uuid.NewString()[:8]).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	channel := channelID.String()

	tenOff := []*model.PromotionActionInput{{Type: "core.fixed_off_subtotal", Params: map[string]any{"cents": 1000}}}
	tenPercent := []*model.PromotionActionInput{{Type: "core.percent_off_subtotal", Params: map[string]any{"bps": 1000}}}
	spend := []*model.PromotionConditionInput{{Type: "core.all_of", Params: map[string]any{"conditions": []any{
		map[string]any{"type": "core.cart_subtotal_range", "params": map[string]any{"min_cents": 5000}}}}}}
	create := func(channelID *string, conds []*model.PromotionConditionInput, acts []*model.PromotionActionInput) (*model.PromotionRule, error) {
		return m.CreatePromotionRule(admin, model.CreatePromotionRuleInput{
			Slug: "amt-" + uuid.NewString()[:8], Name: "Amounts", ChannelID: channelID, Conditions: conds, Actions: acts})
	}
	needs := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, promotion.ErrAmountNeedsChannel) {
			t.Errorf("%s: err = %v, want ErrAmountNeedsChannel", what, err)
			return
		}
		// The form marks the channel picker from extensions.field, where it used to look for "money amount" in the sentence
		var detailed interface{ ErrorExtensions() map[string]any }
		if !errors.As(err, &detailed) || detailed.ErrorExtensions()["field"] != "channelId" || apperr.CodeOf(err) != "PROMOTION_AMOUNT_NEEDS_CHANNEL" {
			t.Errorf("%s: answered %s without extensions.field = channelId", what, apperr.CodeOf(err))
		}
	}

	_, err := create(nil, nil, tenOff)
	needs("a global rule with an amount in an action", err)
	_, err = create(nil, spend, tenPercent)
	needs("a global rule with an amount in a nested condition", err)
	if rule, err := create(nil, nil, tenPercent); err != nil || rule.NeedsChannel {
		t.Errorf("a global rule with no amount: needsChannel %v, err %v", rule != nil && rule.NeedsChannel, err)
	}
	onChannel, err := create(&channel, spend, tenOff)
	if err != nil || onChannel.NeedsChannel {
		t.Fatalf("a channel's rule with amounts: needsChannel %v, err %v", onChannel != nil && onChannel.NeedsChannel, err)
	}
	// Taking the channel away from a rule that holds amounts is the same refusal
	everywhere := ""
	_, err = m.UpdatePromotionRule(admin, model.UpdatePromotionRuleInput{ID: onChannel.ID, ChannelID: &everywhere})
	needs("moving a rule with amounts to all channels", err)

	// A rule from before the check: global, ten off, written straight to the tables
	old, err := repo.CreateRule(ctx, promotion.Rule{Slug: "old-" + uuid.NewString()[:8], Name: "Old", IsActive: true, StopAfterApply: promotion.StopNone})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceRuleActions(ctx, old.ID, []promotion.Action{{Type: "core.fixed_off_subtotal", Params: json.RawMessage(`{"cents": 1000}`)}}); err != nil {
		t.Fatal(err)
	}
	oldID := old.ID.String()
	read, err := q.PromotionRule(admin, oldID)
	if err != nil || !read.NeedsChannel {
		t.Fatalf("the old rule reads needsChannel %v (%v), want true", read != nil && read.NeedsChannel, err)
	}
	list, err := q.PromotionRules(admin, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	flagged := map[string]bool{}
	for _, r := range list.Items {
		flagged[r.ID] = r.NeedsChannel
	}
	if !flagged[oldID] || flagged[onChannel.ID] {
		t.Errorf("in the list the old rule needsChannel = %v and the channel's = %v, want true and false", flagged[oldID], flagged[onChannel.ID])
	}

	// It can still be renamed and paused - and the editor sends the lists back unchanged on every save
	renamed, paused := "Old, renamed", false
	same := []*model.PromotionActionInput{{Type: "core.fixed_off_subtotal", Params: map[string]any{"cents": 1000}}}
	if got, err := m.UpdatePromotionRule(admin, model.UpdatePromotionRuleInput{ID: oldID, Name: &renamed}); err != nil || got.Name != renamed || !got.NeedsChannel {
		t.Errorf("a rename of the old rule: %v", err)
	}
	if got, err := m.UpdatePromotionRule(admin, model.UpdatePromotionRuleInput{ID: oldID, IsActive: &paused, Conditions: []*model.PromotionConditionInput{}, Actions: same}); err != nil || got.IsActive {
		t.Errorf("a pause that sends the same lists back: %v", err)
	}
	// What it does cannot change while it stays global
	_, err = m.UpdatePromotionRule(admin, model.UpdatePromotionRuleInput{ID: oldID, Conditions: spend})
	needs("a change to the old rule's conditions", err)
	_, err = m.UpdatePromotionRule(admin, model.UpdatePromotionRuleInput{ID: oldID, Actions: []*model.PromotionActionInput{{Type: "core.fixed_off_subtotal", Params: map[string]any{"cents": 2000}}}})
	needs("a change to the old rule's amount", err)
	// The ways out: a channel, or no amount
	if got, err := m.UpdatePromotionRule(admin, model.UpdatePromotionRuleInput{ID: oldID, ChannelID: &channel, Actions: []*model.PromotionActionInput{{Type: "core.fixed_off_subtotal", Params: map[string]any{"cents": 2000}}}}); err != nil || got.NeedsChannel {
		t.Errorf("giving the old rule a channel: needsChannel %v, err %v", got != nil && got.NeedsChannel, err)
	}
}
