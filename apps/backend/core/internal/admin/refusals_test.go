package admin

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/graphqlx"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// What the dashboard is answered with, read the way it reads it: through the admin surface's presenter
func answered(t *testing.T, err error) (class, code string) {
	t.Helper()
	if err == nil {
		t.Fatal("the request was not refused")
	}
	got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(context.Background(), err)
	class, _ = got.Extensions["class"].(string)
	code, _ = got.Extensions["code"].(string)
	return class, code
}

func TestABlankRoleNameIsTheAdminsMistake(t *testing.T) {
	h := newHarness(t)
	blank := "   "
	_, err := h.svc.UpdateRole(context.Background(), uuid.New(), UpdateRoleInput{Name: &blank})
	if class, code := answered(t, err); class != "VALIDATION" || code != "INVALID_INPUT" {
		t.Fatalf("a blank role name answered %s/%s, want VALIDATION/INVALID_INPUT", class, code)
	}
}

func TestARoleIsRefusedForWhatWasSent(t *testing.T) {
	h := newHarness(t)
	grant := []RolePermissionScopeInput{{PermissionSlug: "orders.view"}}
	for name, in := range map[string]CreateRoleInput{
		"no name":            {Slug: "ops", Scopes: grant},
		"no slug":            {Name: "Ops", Scopes: grant},
		"an upper-case slug": {Name: "Ops", Slug: "Ops", Scopes: grant},
		"a slug with spaces": {Name: "Ops", Slug: "the ops", Scopes: grant},
		"no grants":          {Name: "Ops", Slug: "ops"},
	} {
		_, err := h.svc.CreateRole(context.Background(), in)
		if class, code := answered(t, err); class != "VALIDATION" || code != "INVALID_INPUT" {
			t.Errorf("%s answered %s/%s, want VALIDATION/INVALID_INPUT", name, class, code)
		}
	}
	if len(h.repo.roles) != 0 {
		t.Error("a refused role reached the repository")
	}
}

func TestASignInIsRefusedAsCredentialsNotAsAFault(t *testing.T) {
	h := newHarness(t)
	h.admin(t, "jane@shop.test")
	off := h.admin(t, "gone@shop.test")
	off.IsActive = false
	ctx := context.Background()

	_, err := h.svc.Authenticate(ctx, "nobody@shop.test", testPassword, "")
	if class, code := answered(t, err); class != "UNAUTHENTICATED" || code != "INVALID_CREDENTIALS" {
		t.Errorf("an unknown email answered %s/%s", class, code)
	}
	_, wrong := h.svc.Authenticate(ctx, "jane@shop.test", "not the password", "")
	if class, code := answered(t, wrong); class != "UNAUTHENTICATED" || code != "INVALID_CREDENTIALS" {
		t.Errorf("a wrong password answered %s/%s", class, code)
	}
	if err.Error() != wrong.Error() {
		t.Errorf("an unknown email reads %q and a wrong password %q: the two must not be told apart", err, wrong)
	}
	_, err = h.svc.Authenticate(ctx, "gone@shop.test", testPassword, "")
	if class, code := answered(t, err); class != "UNAUTHENTICATED" || code != "ACCOUNT_DISABLED" {
		t.Errorf("a disabled account answered %s/%s", class, code)
	}
	_, err = h.svc.SignInVouched(ctx, off.ID, "", true)
	if class, code := answered(t, err); class != "UNAUTHENTICATED" || code != "ACCOUNT_DISABLED" {
		t.Errorf("a disabled account vouched for by a provider answered %s/%s", class, code)
	}
}

func TestAWrongSecondFactorIsRefusedByClass(t *testing.T) {
	h := newHarness(t)
	u := h.admin(t, "jane@shop.test")
	secret := h.withTotp(t, u)
	ctx := context.Background()

	_, err := h.svc.Authenticate(ctx, u.Email, testPassword, wrongCode(h.code(t, secret)))
	if class, code := answered(t, err); class != "UNAUTHENTICATED" || code != "INVALID_CREDENTIALS" {
		t.Errorf("a wrong code at sign-in answered %s/%s", class, code)
	}
	err = h.svc.TotpDisable(ctx, u.ID, wrongCode(h.code(t, secret)))
	if class, code := answered(t, err); class != "VALIDATION" || code != "TOTP_CODE_INVALID" {
		t.Errorf("a wrong code when turning two-factor off answered %s/%s", class, code)
	}
}

func TestTwoFactorSetupWithoutAKeyIsUnavailable(t *testing.T) {
	h := newHarness(t)
	u := h.admin(t, "jane@shop.test")
	h.svc.SetSecretsCipher(nil)
	_, _, err := h.svc.TotpSetup(context.Background(), u.ID)
	if class, code := answered(t, err); class != "UNAVAILABLE" || code != "NOT_CONFIGURED" {
		t.Errorf("setup with no encryption key answered %s/%s", class, code)
	}
}

func TestAWrongCurrentPasswordIsTheAdminsMistake(t *testing.T) {
	h := newHarness(t)
	u := h.admin(t, "jane@shop.test")
	err := h.svc.ChangePassword(context.Background(), u.ID, "not the password", "a brand new passphrase 99")
	if class, _ := answered(t, err); class != "VALIDATION" {
		t.Errorf("a wrong current password answered class %s, want VALIDATION", class)
	}
	if errors.Is(err, ErrAdminNotFound) || apperr.CodeOf(err) == "INTERNAL" {
		t.Errorf("a wrong current password answered %v", err)
	}
}
