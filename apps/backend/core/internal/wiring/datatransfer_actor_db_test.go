package wiring

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	"github.com/skeletg/skelet/apps/backend/core/internal/datajob"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/integration"
	"github.com/skeletg/skelet/apps/backend/core/internal/permission"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

type actorsRig struct {
	actors  jobActors
	admins  *admin.Service
	tokens  *integration.Service
	channel uuid.UUID
	other   uuid.UUID
	now     time.Time
}

func newActorsRig(t *testing.T) *actorsRig {
	t.Helper()
	conn := testdb.Require(t)
	if err := permission.Sync(context.Background(), db.New(conn), txrunner.New(conn)); err != nil {
		t.Fatalf("sync permissions: %v", err)
	}
	rig := &actorsRig{
		admins: admin.NewService(admin.NewRepository(db.New(conn), txrunner.New(conn))),
		tokens: integration.NewService(integration.NewRepository(db.New(conn), txrunner.New(conn))),
		now:    time.Now(),
	}
	rig.actors = jobActors{admins: rig.admins, integrations: rig.tokens, now: func() time.Time { return rig.now }}
	if err := conn.QueryRow(`SELECT id FROM channels ORDER BY created_at LIMIT 1`).Scan(&rig.channel); err != nil {
		t.Fatalf("no channel: %v", err)
	}
	if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code, default_locale)
		SELECT $1, $1, currency_code, default_locale FROM channels WHERE id = $2 RETURNING id`, "ja-"+uuid.NewString()[:8], rig.channel).Scan(&rig.other); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM channels WHERE id = $1`, rig.other) })
	return rig
}

func (r *actorsRig) role(t *testing.T, scopes ...admin.RolePermissionScopeInput) admin.Role {
	t.Helper()
	slug := "ja-" + uuid.NewString()[:8]
	role, err := r.admins.CreateRole(context.Background(), admin.CreateRoleInput{Name: slug, Slug: slug, Scopes: scopes})
	if err != nil {
		t.Fatalf("seed role: %v", err)
	}
	return role
}

func (r *actorsRig) admin(t *testing.T, roles ...admin.Role) admin.AdminUser {
	t.Helper()
	slugs := make([]string, len(roles))
	for i, role := range roles {
		slugs[i] = role.Slug
	}
	u, err := r.admins.CreateAdmin(context.Background(), "ja-"+uuid.NewString()[:8]+"@example.invalid", "Correct-Horse-9-battery", "J", "A", slugs)
	if err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	return u
}

// What the runner asks of a job's actor: the context, then the permission, on a fresh lookup each time
func (r *actorsRig) may(adminID, tokenID uuid.UUID, res dataio.Resource, channel uuid.UUID) error {
	ctx, err := r.actors.As(context.Background(), adminID, tokenID)
	if err != nil {
		return err
	}
	return r.actors.MayImport(ctx, res, channel)
}

var (
	stockLike   = dataio.Resource{Slug: "stock-like", ImportPermission: "inventory.manage"}
	catalogLike = dataio.Resource{Slug: "catalog-like", ImportPermission: "catalog.manage", RequireGlobalImport: true}
)

// An import is judged on the grants its admin holds when it runs, not on the ones they held when they uploaded the file
func TestAQueuedImportFollowsItsAdminsGrants(t *testing.T) {
	rig := newActorsRig(t)
	ctx := context.Background()
	own := rig.channel
	scoped := rig.role(t, admin.RolePermissionScopeInput{PermissionSlug: "inventory.manage", ChannelID: &own})
	u := rig.admin(t, scoped)

	if err := rig.may(u.ID, uuid.Nil, stockLike, own); err != nil {
		t.Fatalf("an admin holding the permission on the job's channel: %v", err)
	}
	for name, tc := range map[string]struct {
		res     dataio.Resource
		channel uuid.UUID
	}{
		"another channel":                  {stockLike, rig.other},
		"no channel, which is every one":   {stockLike, uuid.Nil},
		"a resource that imports globally": {catalogLike, own},
	} {
		if err := rig.may(u.ID, uuid.Nil, tc.res, tc.channel); !errors.Is(err, datajob.ErrNotPermitted) {
			t.Errorf("%s: %v, want ErrNotPermitted", name, err)
		}
	}

	// The grant goes while the job waits
	if _, err := rig.admins.Update(ctx, u.ID, admin.UpdateAdminUserInput{FirstName: "J", LastName: "A", RoleSlugs: []string{}}); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(u.ID, uuid.Nil, stockLike, own); !errors.Is(err, datajob.ErrNotPermitted) {
		t.Errorf("after the role was taken away: %v, want ErrNotPermitted", err)
	}

	// And comes back, and the role itself loses the permission
	if _, err := rig.admins.Update(ctx, u.ID, admin.UpdateAdminUserInput{FirstName: "J", LastName: "A", RoleSlugs: []string{scoped.Slug}}); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(u.ID, uuid.Nil, stockLike, own); err != nil {
		t.Fatalf("after the role was given back: %v", err)
	}
	if _, err := rig.admins.UpdateRole(ctx, scoped.ID, admin.UpdateRoleInput{UpdateScopes: true, Scopes: []admin.RolePermissionScopeInput{{PermissionSlug: "inventory.view", ChannelID: &own}}}); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(u.ID, uuid.Nil, stockLike, own); !errors.Is(err, datajob.ErrNotPermitted) {
		t.Errorf("after the role lost the permission: %v, want ErrNotPermitted", err)
	}
}

func TestAQueuedImportStopsWhenItsAdminIsDeactivatedOrDeleted(t *testing.T) {
	rig := newActorsRig(t)
	ctx := context.Background()
	u := rig.admin(t, rig.role(t, admin.RolePermissionScopeInput{PermissionSlug: "inventory.manage"}))
	if err := rig.may(u.ID, uuid.Nil, stockLike, uuid.Nil); err != nil {
		t.Fatalf("a global grant, no channel: %v", err)
	}

	off := false
	if _, err := rig.admins.Update(ctx, u.ID, admin.UpdateAdminUserInput{FirstName: "J", LastName: "A", IsActive: &off}); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(u.ID, uuid.Nil, stockLike, uuid.Nil); !errors.Is(err, datajob.ErrActorInactive) {
		t.Errorf("a deactivated admin: %v, want ErrActorInactive", err)
	}
	if err := rig.admins.Delete(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(u.ID, uuid.Nil, stockLike, uuid.Nil); !errors.Is(err, datajob.ErrActorInactive) {
		t.Errorf("a deleted admin: %v, want ErrActorInactive", err)
	}
	// Deleting the admin clears them from the job, which then names nobody
	if err := rig.may(uuid.Nil, uuid.Nil, stockLike, uuid.Nil); !errors.Is(err, datajob.ErrActorInactive) {
		t.Errorf("a job with no actor: %v, want ErrActorInactive", err)
	}
}

// A superuser is one for as long as the row says so, and the context the rows run in says the same
func TestAQueuedImportRunsAsItsAdminAsTheyAreNow(t *testing.T) {
	rig := newActorsRig(t)
	conn := testdb.Require(t)
	u := rig.admin(t)
	ctx, err := rig.actors.As(context.Background(), u.ID, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	claims, ok := auth.AdminFromContext(ctx)
	if !ok || claims.AdminID != u.ID || claims.Email != u.Email || claims.IsSuperuser {
		t.Fatalf("the context carries %+v, want the admin, not a superuser", claims)
	}
	if auth.RequestCacheFrom(ctx) == nil {
		t.Error("no request cache: every row's check would read the grants again")
	}
	if err := rig.actors.MayImport(ctx, catalogLike, uuid.Nil); !errors.Is(err, datajob.ErrNotPermitted) {
		t.Errorf("an admin with no roles: %v, want ErrNotPermitted", err)
	}

	if _, err := conn.Exec(`UPDATE admin_users SET is_superuser = true WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(u.ID, uuid.Nil, catalogLike, uuid.Nil); err != nil {
		t.Errorf("promoted to superuser since: %v", err)
	}
	if _, err := conn.Exec(`UPDATE admin_users SET is_superuser = false WHERE id = $1`, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(u.ID, uuid.Nil, catalogLike, uuid.Nil); !errors.Is(err, datajob.ErrNotPermitted) {
		t.Errorf("demoted since: %v, want ErrNotPermitted", err)
	}
}

func TestAQueuedImportFollowsItsToken(t *testing.T) {
	rig := newActorsRig(t)
	ctx := context.Background()
	own := rig.channel
	mint := func(pin *uuid.UUID, perms ...string) integration.Integration {
		made, err := rig.tokens.Create(ctx, integration.CreateIntegrationInput{Name: "ja-" + uuid.NewString()[:8], Permissions: perms, ChannelID: pin})
		if err != nil {
			t.Fatalf("seed token: %v", err)
		}
		t.Cleanup(func() { _ = rig.tokens.Delete(context.Background(), made.Integration.ID) })
		return made.Integration
	}

	global := mint(nil, "inventory.manage")
	if err := rig.may(uuid.Nil, global.ID, stockLike, uuid.Nil); err != nil {
		t.Fatalf("an unpinned token holding the permission: %v", err)
	}
	as, err := rig.actors.As(ctx, uuid.Nil, global.ID)
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := auth.ApiTokenFromContext(as); !ok || c.TokenID != global.ID || c.Name != global.Name {
		t.Errorf("the context carries %+v, want the token", c)
	}

	pinned := mint(&own, "inventory.manage")
	if err := rig.may(uuid.Nil, pinned.ID, stockLike, own); err != nil {
		t.Errorf("a token pinned to the job's channel: %v", err)
	}
	if err := rig.may(uuid.Nil, pinned.ID, stockLike, rig.other); !errors.Is(err, datajob.ErrNotPermitted) {
		t.Errorf("a pinned token on another channel: %v, want ErrNotPermitted", err)
	}
	if err := rig.may(uuid.Nil, pinned.ID, stockLike, uuid.Nil); !errors.Is(err, datajob.ErrNotPermitted) {
		t.Errorf("a pinned token on every channel: %v, want ErrNotPermitted", err)
	}

	// Its permissions change while the job waits
	if _, err := rig.tokens.Update(ctx, integration.UpdateIntegrationInput{ID: global.ID, PermissionSlugs: []string{"inventory.view"}}); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(uuid.Nil, global.ID, stockLike, uuid.Nil); !errors.Is(err, datajob.ErrNotPermitted) {
		t.Errorf("after the token lost the permission: %v, want ErrNotPermitted", err)
	}

	// It runs out
	expiring := mint(nil, "inventory.manage")
	at := rig.now.Add(time.Hour)
	if _, err := rig.tokens.Update(ctx, integration.UpdateIntegrationInput{ID: expiring.ID, ExpiresAt: &at}); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(uuid.Nil, expiring.ID, stockLike, uuid.Nil); err != nil {
		t.Errorf("a token with an hour left: %v", err)
	}
	rig.now = rig.now.Add(2 * time.Hour)
	if err := rig.may(uuid.Nil, expiring.ID, stockLike, uuid.Nil); !errors.Is(err, datajob.ErrActorInactive) {
		t.Errorf("an expired token: %v, want ErrActorInactive", err)
	}

	// It is switched off, then deleted
	if _, err := rig.tokens.SetActive(ctx, pinned.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(uuid.Nil, pinned.ID, stockLike, own); !errors.Is(err, datajob.ErrActorInactive) {
		t.Errorf("a disabled token: %v, want ErrActorInactive", err)
	}
	if err := rig.tokens.Delete(ctx, pinned.ID); err != nil {
		t.Fatal(err)
	}
	if err := rig.may(uuid.Nil, pinned.ID, stockLike, own); !errors.Is(err, datajob.ErrActorInactive) {
		t.Errorf("a deleted token: %v, want ErrActorInactive", err)
	}
}

// An outage is not a revoked grant: the job fails saying what went wrong, not that the uploader lost access
func TestALookupThatFailsIsNotARefusal(t *testing.T) {
	rig := newActorsRig(t)
	u := rig.admin(t)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := rig.actors.As(gone, u.ID, uuid.Nil)
	if err == nil || errors.Is(err, datajob.ErrActorInactive) || errors.Is(err, sql.ErrNoRows) {
		t.Errorf("a lookup on a dead context: %v, want the failure itself", err)
	}
}
