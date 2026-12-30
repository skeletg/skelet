package urlguard

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A target URL is something an admin or an integrator typed, so each refusal is theirs to correct
func TestATargetURLIsRefusedAsInput(t *testing.T) {
	for _, raw := range []string{
		"ftp://example.com/hook",
		"http://[::1/hook", // does not parse at all: the parser's own error used to be handed on with no class
		"https:///no-host",
		"https://user:pass@example.com/hook",
		"http://127.0.0.1/hook",
		"http://169.254.169.254/latest/meta-data",
	} {
		err := ValidateTargetURL(raw, false)
		if apperr.ClassOf(err) != apperr.ClassValidation || apperr.CodeOf(err) != "INVALID_INPUT" {
			t.Errorf("%s answered %s/%v (%v)", raw, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
