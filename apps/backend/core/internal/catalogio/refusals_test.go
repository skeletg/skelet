package catalogio

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// What an import row gets wrong is the file's, and is said with a class so a run's row errors are never read as a server fault
func TestACellThatDoesNotParseIsInput(t *testing.T) {
	if _, err := coerceScalar(catalog.InputTypeNumeric, "twelve"); apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("a number cell answered %v (%v)", apperr.ClassOf(err), err)
	}
	if _, err := coerceScalar(catalog.InputTypeBoolean, "maybe"); apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("a boolean cell answered %v (%v)", apperr.ClassOf(err), err)
	}
	for _, cell := range []string{":2", "SKU-1|SKU-1", "SKU-1:lots"} {
		if _, err := parseGroupedMembers(cell); apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("grouped_members %q answered %s/%v (%v)", cell, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
