package promotion

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A code pattern is something an admin typed
func TestACodePatternThatCannotGenerateIsInput(t *testing.T) {
	for _, pattern := range []string{"", "SPRING", "SPRING-[A", "SPRING-[Z]"} {
		err := NewCodeGenerator(pattern, "", "").Validate()
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("pattern %q answered %s/%v (%v)", pattern, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
