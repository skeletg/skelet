package front

import (
	"path/filepath"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestStorefrontRefusalsCarryAClassAndTheResolversLine(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		code    string
		class   apperr.Class
		message string
	}{
		{"invalidID", invalidID("cart"), "INVALID_ID", apperr.ClassValidation, "invalid cart id"},
		{"invalidID blind", invalidID(""), "INVALID_ID", apperr.ClassValidation, "invalid id"},
		{"storeRequired", storeRequired(), "STORE_REQUIRED", apperr.ClassValidation, "store required"},
		{"selectorRequired", selectorRequired("slug or id is required"), "SELECTOR_REQUIRED", apperr.ClassValidation, "slug or id is required"},
		{"errNotConfigured", errNotConfigured("uploads"), "NOT_CONFIGURED", apperr.ClassUnavailable, "uploads is not configured"},
	}
	for _, tc := range cases {
		if apperr.CodeOf(tc.err) != tc.code || apperr.ClassOf(tc.err) != tc.class || tc.err.Error() != tc.message {
			t.Errorf("%s answered %s/%v %q", tc.name, apperr.CodeOf(tc.err), apperr.ClassOf(tc.err), tc.err.Error())
		}
		ae, _ := apperr.AsAppError(tc.err)
		if file, _ := ae.Source(); filepath.Base(file) != "errors_helpers_test.go" {
			t.Errorf("%s: origin is in %s, want the file that called the helper", tc.name, filepath.Base(file))
		}
	}
}
