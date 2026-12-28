package admin

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/authstore"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// The dashboard ends a session only when the refresh is refused as unauthenticated. Any other answer reads as the server's trouble, so it
// kept a session that was already dead and every request behind it failed, with no way back to the sign-in page
func TestRefreshTokenRefusalIsUnauthenticated(t *testing.T) {
	conn := testdb.Require(t)
	q := db.New(conn)
	ctx := context.Background()
	svc := adminpkg.NewService(adminpkg.NewRepository(q, txrunner.New(conn)))
	// No Valkey client, so the refresh backend runs on Postgres and the whole path stays in one database
	store := auth.NewRefreshStore(authstore.NewRefreshBackend(nil, q, "admin"), authstore.NewSessionLog(q), "admin")
	r := &mutationResolver{&Resolver{AdminSvc: svc, RefreshStore: store}}

	tokenFor := func(t *testing.T) (uuid.UUID, string) {
		t.Helper()
		u, err := svc.CreateAdmin(ctx, "refresh-"+uuid.NewString()[:8]+"@example.invalid", "Correct-Horse-9-battery", "R", "T", nil)
		if err != nil {
			t.Fatalf("seed admin: %v", err)
		}
		t.Cleanup(func() { _ = q.DeleteAdminUser(ctx, u.ID) })
		token, _, err := store.Create(ctx, u.ID, "127.0.0.1", "test")
		if err != nil {
			t.Fatalf("issue refresh token: %v", err)
		}
		return u.ID, token
	}

	disabledID, disabledToken := tokenFor(t)
	if _, err := conn.Exec(`UPDATE admin_users SET is_active = FALSE WHERE id = $1`, disabledID); err != nil {
		t.Fatalf("disable admin: %v", err)
	}
	// The session row goes with the admin; the token itself outlives them, which is the case the resolver has to refuse
	goneID, goneToken := tokenFor(t)
	if _, err := conn.Exec(`DELETE FROM admin_users WHERE id = $1`, goneID); err != nil {
		t.Fatalf("delete admin: %v", err)
	}

	for name, token := range map[string]string{
		"a token the server never issued": "not-a-real-token",
		"a disabled admin's token":        disabledToken,
		"a deleted admin's token":         goneToken,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := r.RefreshToken(ctx, token)
			if !errors.Is(err, auth.ErrInvalidRefreshToken) {
				t.Fatalf("err = %v, want auth.ErrInvalidRefreshToken", err)
			}
			if code, class := apperr.CodeOf(err), apperr.ClassOf(err); code != "INVALID_REFRESH_TOKEN" || class != apperr.ClassAuth {
				t.Errorf("code %q class %v, want INVALID_REFRESH_TOKEN and the auth class", code, class)
			}
		})
	}
}
