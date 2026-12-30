package promotion

import (
	"encoding/json"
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

// A remote condition's or action's params are typed by an admin: ones that are not JSON are refused as input, like every built-in type's
func TestRemoteParamsThatDoNotDecodeAreInput(t *testing.T) {
	for name, validate := range map[string]func(json.RawMessage) error{
		"condition": (&remoteCondition{}).ValidateParams,
		"action":    (&remoteAction{}).ValidateParams,
	} {
		err := validate(json.RawMessage(`{"providerId": 7`))
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
