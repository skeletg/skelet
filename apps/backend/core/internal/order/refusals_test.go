package order

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// An order number format is a setting an admin typed
func TestAnOrderNumberFormatThatCannotNumberIsInput(t *testing.T) {
	for _, format := range []string{"ORD-{nope}", "ORD-{seq:40}", "ORD-{yyyy:4}-{seq}", "ORD-{yyyy}", "ORD {seq}!"} {
		_, err := parseNumberFormat(format)
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%q answered %s/%v (%v)", format, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}

// What a plugin sets on an order being placed is the plugin's code, not the shopper's request: a value it may not set is a fault to report, never a refusal shown to the shopper as theirs
func TestAValueAPluginMayNotSetIsAFaultNotTheShoppersMistake(t *testing.T) {
	o := &OrderPlacing{}
	for name, err := range map[string]error{
		"negative tax":      o.SetPlacingTaxCents(-1),
		"negative shipping": o.SetPlacingShippingCents(-1),
		"a reserved key":    o.SetPlacingMetadata("tracking", "x"),
	} {
		if apperr.ClassOf(err) != apperr.ClassInternal || apperr.IsRefusal(err) {
			t.Errorf("%s answered %s/%v (%v), want INTERNAL", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
