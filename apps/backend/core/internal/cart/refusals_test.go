package cart

import (
	"errors"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A webhook that answers a price or a quantity no cart line can have is the endpoint misbehaving: an outage of that integration to report, not the shopper's mistake
func TestAWebhookAnswerNoLineCanHaveIsTheProvidersFault(t *testing.T) {
	for _, body := range []string{`{"unitPriceCents":-5}`, `{"quantity":0}`} {
		_, err := parseCartLineResponse([]byte(body))
		if apperr.CodeOf(err) != "PROVIDER_BAD_RESPONSE" || apperr.ClassOf(err) != apperr.ClassUnavailable {
			t.Errorf("%s answered %s/%v (%v)", body, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}

func TestAnUnknownOfferLockKeepsItsCodeAndNamesTheLock(t *testing.T) {
	_, err := NormalizeOfferLocks([]string{"moonlight"}, true)
	if !errors.Is(err, ErrOfferLockUnknown) || apperr.CodeOf(err) != "CART_OFFER_LOCK_UNKNOWN" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
	if err == nil || err.Error() != "unknown offer lock\nmoonlight" {
		t.Errorf("message = %q", err)
	}
}

func TestADateOptionThatIsNotADateIsInput(t *testing.T) {
	err := validateDateValue("date", "next tuesday")
	if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}

func TestALineValueAPluginMayNotSetIsAFault(t *testing.T) {
	e := &LineAdding{}
	for name, err := range map[string]error{"a quantity of zero": e.SetLineQuantity(0), "a negative price": e.SetLineUnitPrice(-1)} {
		if apperr.ClassOf(err) != apperr.ClassInternal {
			t.Errorf("%s answered %s/%v (%v), want INTERNAL", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
