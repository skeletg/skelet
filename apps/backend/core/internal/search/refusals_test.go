package search

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Asking to rebuild an index nobody registered names a thing that does not exist; a registry with nothing in it is search not being set up; a registration without a slug is the code's own mistake
func TestTheIndexRegistrySaysWhoseMistakeItIs(t *testing.T) {
	empty := NewIndexRegistry()
	if _, err := empty.ReindexTargets(context.Background(), nil); apperr.ClassOf(err) != apperr.ClassUnavailable {
		t.Errorf("an empty registry answered %v (%v), want UNAVAILABLE", apperr.ClassOf(err), err)
	}
	if _, err := empty.ReindexTargets(context.Background(), []string{"wishlists"}); apperr.CodeOf(err) != "NOT_FOUND" || apperr.ClassOf(err) != apperr.ClassNotFound {
		t.Errorf("an unknown index answered %s/%v (%v), want NOT_FOUND", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
	if err := empty.Register(RegisteredIndex{}); apperr.ClassOf(err) != apperr.ClassInternal {
		t.Errorf("a registration without a slug answered %v (%v), want INTERNAL", apperr.ClassOf(err), err)
	}
}
