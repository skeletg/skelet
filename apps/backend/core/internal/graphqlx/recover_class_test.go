package graphqlx

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A resolver that panics with a string, not an error, is still a fault with a class - INTERNAL, logged at Error and reported
func TestAPanicValueThatIsNotAnErrorIsAFault(t *testing.T) {
	err := panicAsError("index out of range [3] with length 3")
	if apperr.CodeOf(err) != "INTERNAL" || apperr.ClassOf(err) != apperr.ClassInternal {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
