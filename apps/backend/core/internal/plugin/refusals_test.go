package plugin

import (
	"errors"
	"fmt"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A plugin that is off on the channel is a state the admin can change, not a server fault
func TestAPluginSwitchedOffRefusesByItsState(t *testing.T) {
	err := pluginOff("loyalty")
	if apperr.CodeOf(err) != "CONFLICT" || apperr.ClassOf(err) != apperr.ClassConflict {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}

// Whatever a plugin panicked with - a string, a number, an error - is a fault of the plugin's, and is never shown to the caller as theirs
func TestAPanicValueIsAFaultWhateverItWas(t *testing.T) {
	for name, rec := range map[string]any{"a string": "nil map write", "a number": 42} {
		err := errFromPanic(rec)
		if apperr.ClassOf(err) != apperr.ClassInternal || isUserFacing(err) {
			t.Errorf("%s answered %s/%v (%v), want INTERNAL and not user-facing", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
	// A panic that carried a caller's class is still a panic: the name it is given on the way out decides, not what it was holding
	wrapped := fmt.Errorf("%w: %w", ErrPluginPanicked, errFromPanic(apperr.Invalid("sku is required")))
	if !errors.Is(wrapped, ErrPluginPanicked) || apperr.CodeOf(wrapped) != "PLUGIN_PANICKED" || apperr.ClassOf(wrapped) != apperr.ClassInternal || isUserFacing(wrapped) {
		t.Errorf("a panic with a classified error answered %s/%v, want PLUGIN_PANICKED/INTERNAL and not user-facing", apperr.CodeOf(wrapped), apperr.ClassOf(wrapped))
	}
}
