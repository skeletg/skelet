package webform

import (
	"errors"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A form schema that does not validate is still ErrInvalidSchema with the code it had, and the sentence beside it - now classified too - still says what is wrong, down to why a pattern does not compile
func TestAnInvalidFormSchemaKeepsItsCodeAndSaysWhatIsWrong(t *testing.T) {
	cases := map[string][]Field{
		`has invalid type "hologram"`: {{Key: "a", Type: "hologram"}},
		`duplicate field key "a"`:     {{Key: "a", Type: FieldText}, {Key: "a", Type: FieldText}},
		"has an invalid pattern":      {{Key: "a", Type: FieldText, Validation: &Validation{Pattern: "(unclosed"}}},
		"missing closing )":           {{Key: "a", Type: FieldText, Validation: &Validation{Pattern: "(unclosed"}}},
	}
	for want, fields := range cases {
		err := ValidateSchema(fields)
		if !errors.Is(err, ErrInvalidSchema) || apperr.CodeOf(err) != "VALIDATION" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s: answered %s/%v (%v)", want, apperr.CodeOf(err), apperr.ClassOf(err), err)
			continue
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q does not say %q", err.Error(), want)
		}
	}
}
