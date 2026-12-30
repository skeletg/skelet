package scheduler

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestAWebhookJobMethodThatIsNotOneIsInput(t *testing.T) {
	err := validateMethod("TELEPORT")
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
