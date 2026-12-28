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

// A grant held to one locale is how a translator is let in to write German and nothing else. The translation writes checked the
// channel only, so that grant wrote and deleted every locale's wording
func TestRuleTranslationGate(t *testing.T) {
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	ctx := context.Background()
	var own uuid.UUID
	if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code, default_locale)
		SELECT $1, $1, currency_code, default_locale FROM channels WHERE id = $2 RETURNING id`, "pt-"+uuid.NewString()[:8], f.channel).Scan(&own); err != nil {
		t.Fatal(err)
	}
	repo := promotion.NewRepository(db.New(conn))
	rule := func(ch *uuid.UUID) string {
		r, err := repo.CreateRule(ctx, promotion.Rule{Slug: "pt-" + uuid.NewString()[:8], Name: "R", IsActive: true, StopAfterApply: promotion.StopNone, ChannelID: ch})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID.String()
	}
	channelRule, globalRule := rule(&own), rule(nil)

	m := &mutationResolver{&Resolver{AdminSvc: f.svc, PromotionSvc: promotion.NewService(repo)}}
	de := "de"
	_, german := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.manage", ChannelID: &own, Locale: &de}))
	_, everyLocale := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.manage", ChannelID: &own}))
	_, global := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.manage"}))

	upsert := func(c context.Context, ruleID, locale string) error {
		_, err := m.UpsertPromotionRuleContent(c, model.UpsertPromotionRuleContentInput{RuleID: ruleID, Locale: locale, Label: "L"})
		return err
	}
	remove := func(c context.Context, ruleID, locale string) error {
		_, err := m.DeletePromotionRuleContent(c, ruleID, locale)
		return err
	}
	cases := []struct {
		name    string
		do      func(context.Context, string, string) error
		ctx     context.Context
		rule    string
		locale  string
		allowed bool
	}{
		{"a de grant writes de", upsert, german, channelRule, "de", true},
		{"a de grant writes de however it is spelled", upsert, german, channelRule, " DE ", true},
		{"a de grant writes en", upsert, german, channelRule, "en", false},
		{"a de grant deletes en", remove, german, channelRule, "en", false},
		{"a de grant deletes de", remove, german, channelRule, "de", true},
		{"the channel's manager writes en", upsert, everyLocale, channelRule, "en", true},
		{"the channel's manager, global rule", upsert, everyLocale, globalRule, "en", false},
		{"a de grant, global rule", upsert, german, globalRule, "de", false},
		{"manage everywhere, global rule", upsert, global, globalRule, "en", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.do(c.ctx, c.rule, c.locale)
			if c.allowed && err != nil {
				t.Fatalf("refused: %v", err)
			}
			if !c.allowed && !errors.Is(err, auth.ErrForbidden) {
				t.Fatalf("err = %v, want forbidden", err)
			}
		})
	}
}
