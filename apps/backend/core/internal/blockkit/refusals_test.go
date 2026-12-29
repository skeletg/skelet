package blockkit

import (
	"errors"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A document that does not validate is the editor's to correct, and it keeps the code the dashboard knows it by even though the sentence beside it now has a class of its own
func TestAnInvalidDocumentKeepsItsCodeAndSaysWhatIsWrong(t *testing.T) {
	cases := map[string]Document{
		"block 0 has no type":         {Blocks: []Block{{ID: "a"}}},
		"block 0 (hero) has no id":    {Blocks: []Block{{Type: "hero"}}},
		`block id "a" is used twice`:  {Blocks: []Block{{ID: "a", Type: "hero"}, {ID: "a", Type: "hero"}}},
		`unknown block type "marquee`: {Blocks: []Block{{ID: "a", Type: "marquee"}}},
	}
	for want, doc := range cases {
		err := Validate(doc, nil)
		if !errors.Is(err, ErrInvalidDocument) {
			t.Errorf("%s: not ErrInvalidDocument: %v", want, err)
		}
		if apperr.CodeOf(err) != "CMS_INVALID_BLOCK_DOCUMENT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s: answered %s/%v", want, apperr.CodeOf(err), apperr.ClassOf(err))
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message %q does not say %q", err.Error(), want)
		}
	}
}

func TestABlockProblemOnItsOwnIsInput(t *testing.T) {
	err := validateBlocks([]Block{{ID: "a"}}, nil, 1, map[string]bool{})
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
