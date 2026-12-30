package backinstock

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestABackInStockRequestMissingItsPartsIsInput(t *testing.T) {
	err := (&Service{}).Record(context.Background(), Request{})
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
