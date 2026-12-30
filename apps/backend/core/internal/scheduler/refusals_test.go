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

// The zone is typed by an admin. time.LoadLocation's error was wrapped with %w, which gave the refusal no class
func TestAScheduleInAZoneThatDoesNotExistIsInput(t *testing.T) {
	err := ValidateScheduleTZ("0 3 * * *", "Mars/Olympus_Mons")
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
