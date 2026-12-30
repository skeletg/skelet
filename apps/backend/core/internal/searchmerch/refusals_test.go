package searchmerch

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestASynonymGroupOfOneTermIsInput(t *testing.T) {
	_, err := (&Service{}).AddSynonym(context.Background(), nil, "sofa")
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
