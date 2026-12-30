package subscription

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestARetryScheduleThatCannotBeOneIsInput(t *testing.T) {
	for _, v := range []string{"0", "soon", "1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20,21"} {
		_, err := parseRetryDays(v)
		if err == nil {
			continue
		}
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%q answered %s/%v (%v)", v, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
	if _, err := parseRetryDays("soon"); err == nil {
		t.Error("a retry of \"soon\" days was accepted")
	}
}

func TestARenewalAmountAPluginMayNotSetIsAFault(t *testing.T) {
	if err := (&Renewing{}).SetRenewalAmount(-1); apperr.ClassOf(err) != apperr.ClassInternal {
		t.Errorf("answered %s/%v (%v), want INTERNAL", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
