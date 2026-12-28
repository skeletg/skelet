package admin

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// The pill is the third piece of a translation. A client written before it existed sends the label and the terms only - that write
// must not blank a pill someone else saved
func TestRuleContentPillTextRoundTrip(t *testing.T) {
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	ctx := context.Background()
	repo := promotion.NewRepository(db.New(conn))
	rule, err := repo.CreateRule(ctx, promotion.Rule{Slug: "pp-" + uuid.NewString()[:8], Name: "R", IsActive: true, StopAfterApply: promotion.StopNone})
	if err != nil {
		t.Fatal(err)
	}
	res := &Resolver{AdminSvc: f.svc, PromotionSvc: promotion.NewService(repo)}
	m := &mutationResolver{res}
	_, admin := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "promotions.manage"}))

	upsert := func(label string, pill *string) *model.PromotionRuleContent {
		t.Helper()
		row, err := m.UpsertPromotionRuleContent(admin, model.UpsertPromotionRuleContentInput{RuleID: rule.ID.String(), Locale: "de", Label: label, PillText: pill})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	angebot, none := "Angebot", ""
	if row := upsert("Sommerschluss", &angebot); row.PillText != "Angebot" {
		t.Errorf("a pill written with the translation came back as %q", row.PillText)
	}
	if row := upsert("Sommerschlussverkauf", nil); row.PillText != "Angebot" || row.Label != "Sommerschlussverkauf" {
		t.Errorf("a write that names no pill left label %q, pill %q - want the label changed and the pill kept", row.Label, row.PillText)
	}
	contents, err := (&promotionRuleResolver{res}).Contents(admin, promotionRuleToModel(rule))
	if err != nil {
		t.Fatal(err)
	}
	if len(contents) != 1 || contents[0].PillText != "Angebot" {
		t.Errorf("the rule's contents = %+v, want one de row with its pill", contents)
	}
	if row := upsert("Sommerschlussverkauf", &none); row.PillText != "" {
		t.Errorf("an empty pill left %q, want it removed", row.PillText)
	}
}
