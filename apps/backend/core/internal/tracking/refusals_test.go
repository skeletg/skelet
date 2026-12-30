package tracking

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestATrackingEventMissingItsPartsIsInput(t *testing.T) {
	err := (&Service{}).Track(context.Background(), Event{})
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
