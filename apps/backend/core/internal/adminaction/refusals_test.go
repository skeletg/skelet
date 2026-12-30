package adminaction

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Arguments an admin typed wrong are the admin's mistake; a definition that is wrong is the code's
func TestArgumentsAreRefusedAsInputAndDefinitionsAsFaults(t *testing.T) {
	schema := []Argument{
		{Name: "days", Type: ArgInt, Required: true},
		{Name: "mode", Type: ArgSelect, Options: []ArgumentOption{{Value: "soft"}}},
	}
	for name, raw := range map[string]map[string]any{
		"an unknown argument":  {"days": 3, "nope": 1},
		"a missing argument":   {},
		"a string for an int":  {"days": "three"},
		"a value not on offer": {"days": 3, "mode": "hard"},
	} {
		_, err := validateArgs(schema, raw)
		if apperr.ClassOf(err) != apperr.ClassValidation || apperr.CodeOf(err) != "INVALID_INPUT" {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
	if _, err := coerceValue(Argument{Name: "x", Type: "tuple"}, "v"); apperr.ClassOf(err) != apperr.ClassInternal {
		t.Errorf("an argument type nobody implemented answered %v (%v), want INTERNAL", apperr.ClassOf(err), err)
	}
	if err := validateDefinition(Definition{}); apperr.ClassOf(err) != apperr.ClassInternal {
		t.Errorf("a malformed definition answered %v (%v), want INTERNAL", apperr.ClassOf(err), err)
	}
}
