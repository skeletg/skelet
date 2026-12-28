package admin

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion/actions"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion/conditions"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// The simulator answered "why didn't it fire" for no channel at all, so a channel's own rule was never in the trace - and only an
// admin with the global grant could ask. It runs for a channel now, for anyone who may view that channel's promotions
func TestSimulateForAChannel(t *testing.T) {
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	ctx := context.Background()
	actions.Register(promotion.DefaultRegistry)
	conditions.Register(promotion.DefaultRegistry)
	q := db.New(conn)
	repo := promotion.NewRepository(q)
	res := &Resolver{AdminSvc: f.svc, PromotionSvc: promotion.NewService(repo), ChannelSvc: channel.NewService(channel.NewRepository(q, txrunner.New(conn)))}
	query := &queryResolver{res}

	seedChannel := func() uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code) VALUES ($1, 'sim', 'EUR') RETURNING id`, "sim-"+uuid.NewString()[:8]).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	mine, theirs := seedChannel(), seedChannel()
	rule, err := repo.CreateRule(ctx, promotion.Rule{Slug: "sim-" + uuid.NewString()[:8], Name: "Mine", IsActive: true, StopAfterApply: promotion.StopNone, ChannelID: &mine})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceRuleActions(ctx, rule.ID, []promotion.Action{{Type: "core.percent_off_subtotal", Params: json.RawMessage(`{"bps":1000}`)}}); err != nil {
		t.Fatal(err)
	}

	_, scoped := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view", ChannelID: &mine}))
	_, global := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.view"}))
	_, other := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "orders.view"}))
	simulate := func(admin context.Context, channelID *uuid.UUID) (*model.PromotionSimulationResult, error) {
		in := model.PromotionSimulationInput{SubtotalCents: 5000, Lines: []*model.PromotionSimulationLineInput{{ProductSku: "mug", Quantity: 1, UnitPriceCents: 5000}}}
		if channelID != nil {
			id := channelID.String()
			in.ChannelID = &id
		}
		return query.SimulatePromotion(admin, in)
	}
	fired := func(r *model.PromotionSimulationResult) bool {
		for _, tr := range r.Trace {
			if tr.RuleID == rule.ID.String() {
				return tr.Matched && tr.DiscountCents == 500
			}
		}
		return false
	}

	for _, c := range []struct {
		name    string
		admin   context.Context
		channel *uuid.UUID
		allowed bool
		fires   bool
	}{
		{"a channel admin on their channel", scoped, &mine, true, true},
		{"a channel admin on another channel", scoped, &theirs, false, false},
		{"a channel admin with no channel", scoped, nil, false, false},
		{"a global admin on a channel", global, &mine, true, true},
		{"a global admin on a channel with no such rule", global, &theirs, true, false},
		{"a global admin with no channel, as before", global, nil, true, false},
		{"an admin without the permission", other, &mine, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := simulate(c.admin, c.channel)
			if !c.allowed {
				if !errors.Is(err, auth.ErrForbidden) {
					t.Fatalf("err = %v, want forbidden", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if fired(got) != c.fires {
				t.Errorf("the channel's rule fired = %v, want %v (trace %d entries)", fired(got), c.fires, len(got.Trace))
			}
		})
	}

	nowhere := uuid.New()
	if _, err := simulate(global, &nowhere); !errors.Is(err, channel.ErrChannelNotFound) {
		t.Errorf("a channel that does not exist: err = %v, want ErrChannelNotFound", err)
	}
	bad := "not-a-uuid"
	if _, err := query.SimulatePromotion(global, model.PromotionSimulationInput{ChannelID: &bad}); err == nil {
		t.Error("a channel id that is not an id was accepted")
	}
}
