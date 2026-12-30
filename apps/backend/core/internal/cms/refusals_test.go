package cms

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A field value of the wrong shape is the editor's mistake
func TestAFieldValueOfTheWrongShapeIsInput(t *testing.T) {
	cases := []struct {
		name string
		t    InputType
		v    any
	}{
		{"a number where text goes", InputText, 3},
		{"words where a number goes", InputNumber, "twelve"},
		{"a list where a number goes", InputNumber, []any{1}},
		{"text where a yes or no goes", InputBoolean, "maybe"},
		{"an asset id that is not one", InputAsset, "hero.png"},
		{"a list with an asset id that is not one", InputAssets, []any{"hero.png"}},
	}
	for _, tc := range cases {
		_, err := coerceFieldValue(tc.t, tc.v)
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s answered %s/%v (%v)", tc.name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
