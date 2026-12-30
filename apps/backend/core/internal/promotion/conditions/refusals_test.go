package conditions

import (
	"encoding/json"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// The zone of a schedule condition is typed by an admin. time.LoadLocation's error was wrapped with %w, which gave the refusal no class
func TestAScheduleInAZoneThatDoesNotExistIsInput(t *testing.T) {
	err := schedule{}.ValidateParams(json.RawMessage(`{"days":[1],"timezone":"Mars/Olympus_Mons"}`))
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
