package admin

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/inventory"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

func TestAdjustmentReasonsAreReadWithInventoryViewAndChangedWithInventoryManage(t *testing.T) {
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	tx := txrunner.New(conn)
	r := &Resolver{AdminSvc: f.svc, InventorySvc: inventory.NewService(inventory.NewRepository(db.New(conn), tx), tx)}
	q, m := &queryResolver{r}, &mutationResolver{r}

	newInput := func() model.CreateInventoryAdjustmentReasonInput {
		return model.CreateInventoryAdjustmentReasonInput{Code: "api-" + uuid.NewString()[:8], Name: "From the API"}
	}

	// Nobody signed in: every operation refuses before it reads or writes
	anon := context.Background()
	if _, err := q.InventoryAdjustmentReasons(anon, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("anonymous list: err = %v, want ErrUnauthenticated", err)
	}
	if _, err := m.CreateInventoryAdjustmentReason(anon, newInput()); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("anonymous create: err = %v, want ErrUnauthenticated", err)
	}
	if _, err := m.UpdateInventoryAdjustmentReason(anon, model.UpdateInventoryAdjustmentReasonInput{ID: uuid.NewString()}); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("anonymous update: err = %v, want ErrUnauthenticated", err)
	}
	if _, err := m.DeleteInventoryAdjustmentReason(anon, uuid.NewString()); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("anonymous delete: err = %v, want ErrUnauthenticated", err)
	}

	// inventory.view reads the list and changes nothing
	_, viewer := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.view"}))
	listed, err := q.InventoryAdjustmentReasons(viewer, nil)
	if err != nil || len(listed) < 6 {
		t.Fatalf("viewer list = %d reasons, %v - want the seeded six", len(listed), err)
	}
	if _, err := m.CreateInventoryAdjustmentReason(viewer, newInput()); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("viewer create: err = %v, want ErrForbidden", err)
	}
	if _, err := m.UpdateInventoryAdjustmentReason(viewer, model.UpdateInventoryAdjustmentReasonInput{ID: listed[0].ID}); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("viewer update: err = %v, want ErrForbidden", err)
	}
	if _, err := m.DeleteInventoryAdjustmentReason(viewer, listed[0].ID); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("viewer delete: err = %v, want ErrForbidden", err)
	}

	// The list is global, so inventory.manage on one channel changes none of it - the rule locations follow
	ch := f.channel
	_, scoped := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.manage", ChannelID: &ch}))
	if _, err := m.CreateInventoryAdjustmentReason(scoped, newInput()); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("channel-scoped create: err = %v, want ErrForbidden", err)
	}
	if _, err := m.UpdateInventoryAdjustmentReason(scoped, model.UpdateInventoryAdjustmentReasonInput{ID: listed[0].ID}); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("channel-scoped update: err = %v, want ErrForbidden", err)
	}
	if _, err := m.DeleteInventoryAdjustmentReason(scoped, listed[0].ID); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("channel-scoped delete: err = %v, want ErrForbidden", err)
	}

	// inventory.manage on every channel creates one (active unless told otherwise), edits it and deletes it
	_, manager := f.admin(t, f.role(t,
		adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.view"},
		adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.manage"},
	))
	in := newInput()
	created, err := m.CreateInventoryAdjustmentReason(manager, in)
	if err != nil {
		t.Fatal(err)
	}
	if created.Code != in.Code || created.Name != "From the API" || !created.IsActive {
		t.Fatalf("created = %+v", created)
	}
	name, off := "Renamed", false
	updated, err := m.UpdateInventoryAdjustmentReason(manager, model.UpdateInventoryAdjustmentReasonInput{ID: created.ID, Name: &name, IsActive: &off})
	if err != nil || updated.Code != in.Code || updated.Name != "Renamed" || updated.IsActive {
		t.Fatalf("updated = %+v, %v", updated, err)
	}
	inList := func(ctx context.Context, includeInactive *bool) bool {
		rows, err := q.InventoryAdjustmentReasons(ctx, includeInactive)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.ID == created.ID {
				return true
			}
		}
		return false
	}
	yes := true
	if inList(manager, nil) || !inList(manager, &yes) {
		t.Error("an inactive reason belongs in the list only when includeInactive is true")
	}

	// An integration's token is held to the same two permissions
	tokenID := uuid.New()
	viewToken := auth.WithApiToken(context.Background(), &auth.ApiTokenClaims{TokenID: tokenID, Name: "ERP sync", Permissions: map[string]struct{}{"inventory.view": {}}})
	if !inList(viewToken, &yes) {
		t.Error("a token holding inventory.view could not read the list")
	}
	if _, err := m.DeleteInventoryAdjustmentReason(viewToken, created.ID); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("view token delete: err = %v, want ErrForbidden", err)
	}
	pinned := auth.WithApiToken(context.Background(), &auth.ApiTokenClaims{TokenID: tokenID, Name: "ERP sync", Permissions: map[string]struct{}{"inventory.manage": {}}, ChannelID: &ch})
	if _, err := m.DeleteInventoryAdjustmentReason(pinned, created.ID); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("channel-pinned token delete: err = %v, want ErrForbidden", err)
	}
	manageToken := auth.WithApiToken(context.Background(), &auth.ApiTokenClaims{TokenID: tokenID, Name: "ERP sync", Permissions: map[string]struct{}{"inventory.manage": {}}})
	if ok, err := m.DeleteInventoryAdjustmentReason(manageToken, created.ID); err != nil || !ok {
		t.Fatalf("manage token delete = %v, %v", ok, err)
	}
	if _, err := m.DeleteInventoryAdjustmentReason(manager, created.ID); !errors.Is(err, inventory.ErrReasonNotFound) {
		t.Errorf("delete of a deleted reason: err = %v, want ErrReasonNotFound", err)
	}
}
