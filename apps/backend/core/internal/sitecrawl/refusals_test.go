package sitecrawl

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestABaseURLThatCannotBeCrawledIsInput(t *testing.T) {
	for _, base := range []string{"ftp://shop.test", "https://", "http://[::1"} {
		_, err := New(Options{BaseURL: base})
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%q answered %s/%v (%v)", base, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
