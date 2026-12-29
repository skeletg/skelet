package inventory

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

func reasonCodes(reasons []AdjustmentReason) []string {
	out := make([]string, len(reasons))
	for i, r := range reasons {
		out[i] = r.Code
	}
	return out
}

func TestAdjustmentReasonsStartWithSixAndAreTheMerchantsToManage(t *testing.T) {
	conn := testdb.Require(t)
	tx := txrunner.New(conn)
	svc := NewService(NewRepository(db.New(conn), tx), tx)
	ctx := t.Context()

	// What every install starts with, in the order the list shows them
	seeded, err := svc.ListAdjustmentReasons(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"received", "returned_to_supplier", "damaged", "lost", "found", "stock_count"}
	got := reasonCodes(seeded)
	if len(got) < len(want) {
		t.Fatalf("seeded reasons = %v, want at least %v", got, want)
	}
	for i, code := range want {
		if got[i] != code || !seeded[i].IsActive || seeded[i].Name == "" {
			t.Fatalf("seeded reasons = %v, want %v first, each active and named", got, want)
		}
	}

	code := "writeoff-" + uuid.NewString()[:8]
	created, err := svc.CreateAdjustmentReason(ctx, CreateAdjustmentReasonInput{Code: code, Name: "  Written off  ", IsActive: true, SortOrder: 900})
	if err != nil {
		t.Fatal(err)
	}
	if created.Code != code || created.Name != "Written off" || !created.IsActive || created.SortOrder != 900 {
		t.Fatalf("created = %+v", created)
	}

	for _, bad := range []string{"", "Has Space", "UPPER", "dot.ted", "ünïcode"} {
		if _, err := svc.CreateAdjustmentReason(ctx, CreateAdjustmentReasonInput{Code: bad, Name: "x", IsActive: true}); !errors.Is(err, ErrReasonInvalidCode) {
			t.Errorf("code %q: err = %v, want ErrReasonInvalidCode", bad, err)
		}
	}
	if _, err := svc.CreateAdjustmentReason(ctx, CreateAdjustmentReasonInput{Code: code, Name: "Again", IsActive: true}); !errors.Is(err, ErrReasonCodeTaken) {
		t.Errorf("taken code: err = %v, want ErrReasonCodeTaken", err)
	}
	if _, err := svc.CreateAdjustmentReason(ctx, CreateAdjustmentReasonInput{Code: "blank-" + uuid.NewString()[:8], Name: "   ", IsActive: true}); !errors.Is(err, ErrReasonNameRequired) {
		t.Errorf("blank name: err = %v, want ErrReasonNameRequired", err)
	}

	// An edit changes the name, the position and whether it is active, and has no way to reach the code
	name, off, order := "Scrapped", false, int32(5)
	updated, err := svc.UpdateAdjustmentReason(ctx, UpdateAdjustmentReasonInput{ID: created.ID, Name: &name, IsActive: &off, SortOrder: &order})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Code != code || updated.Name != "Scrapped" || updated.IsActive || updated.SortOrder != 5 {
		t.Fatalf("updated = %+v", updated)
	}
	// Nil leaves a field alone
	untouched, err := svc.UpdateAdjustmentReason(ctx, UpdateAdjustmentReasonInput{ID: created.ID})
	if err != nil || untouched.Name != "Scrapped" || untouched.IsActive || untouched.SortOrder != 5 {
		t.Fatalf("empty update = %+v, %v", untouched, err)
	}
	blank := " "
	if _, err := svc.UpdateAdjustmentReason(ctx, UpdateAdjustmentReasonInput{ID: created.ID, Name: &blank}); !errors.Is(err, ErrReasonNameRequired) {
		t.Errorf("blank rename: err = %v, want ErrReasonNameRequired", err)
	}

	// Inactive: gone from what a picker reads, still there for the page that manages the list
	active, err := svc.ListAdjustmentReasons(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range active {
		if r.ID == created.ID {
			t.Fatalf("an inactive reason is in the active list: %v", reasonCodes(active))
		}
	}
	all, err := svc.ListAdjustmentReasons(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	// Other tests in the package leave reasons of their own behind, so only this one's place is asserted
	if len(all) == 0 || all[0].ID != created.ID {
		t.Fatalf("all = %v, want the inactive one first at sort order 5", reasonCodes(all))
	}

	if err := svc.DeleteAdjustmentReason(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetAdjustmentReason(ctx, created.ID); !errors.Is(err, ErrReasonNotFound) {
		t.Errorf("after delete: err = %v, want ErrReasonNotFound", err)
	}
	if err := svc.DeleteAdjustmentReason(ctx, created.ID); !errors.Is(err, ErrReasonNotFound) {
		t.Errorf("second delete: err = %v, want ErrReasonNotFound", err)
	}
	missing := "x"
	if _, err := svc.UpdateAdjustmentReason(ctx, UpdateAdjustmentReasonInput{ID: uuid.New(), Name: &missing}); !errors.Is(err, ErrReasonNotFound) {
		t.Errorf("update of a missing reason: err = %v, want ErrReasonNotFound", err)
	}
}
