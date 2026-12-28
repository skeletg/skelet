package admin

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// A coupon code is a secret - whoever can read it can spend it. The field answered anyone who could see the rule, so a view-only admin,
// and an admin of another channel, read every code
func TestRuleCodesNeedManage(t *testing.T) {
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	ctx := context.Background()
	// Channels of its own - a rule left on the fixture's channel is counted by every other test that lists that channel's rules
	channel := func() uuid.UUID {
		var id uuid.UUID
		if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code, default_locale)
			SELECT $1, $1, currency_code, default_locale FROM channels WHERE id = $2 RETURNING id`, "pc-"+uuid.NewString()[:8], f.channel).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	own, other := channel(), channel()
	repo := promotion.NewRepository(db.New(conn))
	rule := func(ch *uuid.UUID) *promotion.Rule {
		r, err := repo.CreateRule(ctx, promotion.Rule{Slug: "pc-" + uuid.NewString()[:8], Name: "R", IsActive: true, StopAfterApply: promotion.StopNone, ChannelID: ch})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.CreateCode(ctx, promotion.Code{RuleID: r.ID, Code: "pc-" + uuid.NewString()[:8], IsActive: true}); err != nil {
			t.Fatal(err)
		}
		return &r
	}
	ownRule, globalRule := rule(&own), rule(nil)

	field := &promotionRuleResolver{&Resolver{AdminSvc: f.svc, PromotionSvc: promotion.NewService(repo)}}
	grant := func(slug string, ch *uuid.UUID) context.Context {
		_, c := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: slug, ChannelID: ch}))
		return c
	}
	cases := []struct {
		name    string
		ctx     context.Context
		rule    *promotion.Rule
		allowed bool
	}{
		{"view only, own channel", grant("promotions.view", &own), ownRule, false},
		{"view on every channel", grant("promotions.view", nil), ownRule, false},
		{"manage on the rule's channel", grant("promotions.manage", &own), ownRule, true},
		{"manage on another channel", grant("promotions.manage", &other), ownRule, false},
		{"manage on every channel", grant("promotions.manage", nil), ownRule, true},
		{"a channel's manager, global rule", grant("promotions.manage", &own), globalRule, false},
		{"manage on every channel, global rule", grant("promotions.manage", nil), globalRule, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			list, err := field.Codes(c.ctx, promotionRuleToModel(*c.rule), nil, nil, nil, nil)
			if !c.allowed {
				// Refused by name, not answered empty - an empty list reads as "this rule has no codes"
				if !errors.Is(err, auth.ErrForbidden) {
					t.Fatalf("err = %v with %d codes, want forbidden", err, codeCount(list))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if list.TotalCount != 1 || len(list.Items) != 1 {
				t.Errorf("total %d, %d items - want the rule's one code", list.TotalCount, len(list.Items))
			}
		})
	}
}

func codeCount(l *model.PromotionCodeList) int {
	if l == nil {
		return 0
	}
	return len(l.Items)
}
