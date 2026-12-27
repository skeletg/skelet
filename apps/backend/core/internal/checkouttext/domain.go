// Package checkouttext keeps what the merchant names at checkout - delivery options, the built-in carrier's shipping methods and payment methods - in each language a channel sells in. The name on the row itself stays the wording for every locale with no translation here
package checkouttext

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Subject is what a translation words
type Subject string

const (
	DeliveryOption Subject = "delivery_option"
	ShippingMethod Subject = "shipping_method"
	PaymentMethod  Subject = "payment_method"
)

// Text is one subject's wording in one locale. Detail is a delivery option's description or an offline payment method's instructions - a shipping method has none. A blank field means "as the row says"
type Text struct {
	Locale string
	Name   string
	Detail string
}

var (
	ErrLocaleRequired  = errors.New("a translation needs a locale")
	ErrDuplicateLocale = errors.New("a locale can be translated once")
	ErrEmpty           = errors.New("a translation needs some wording")
	ErrUnknownSubject  = errors.New("unknown checkout text subject")
	// The payment method was never enabled on the channel, so there is no row for a translation to hang off
	ErrPaymentMethodNotSetUp = errors.New("enable the payment method on this channel before translating it")
)

func init() {
	apperr.RegisterSentinel(ErrLocaleRequired, "CHECKOUT_TEXT_LOCALE_REQUIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrDuplicateLocale, "CHECKOUT_TEXT_LOCALE_DUPLICATE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrEmpty, "CHECKOUT_TEXT_EMPTY", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrUnknownSubject, "CHECKOUT_TEXT_SUBJECT_UNKNOWN", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrPaymentMethodNotSetUp, "CHECKOUT_TEXT_PAYMENT_METHOD_NOT_SET_UP", apperr.ClassValidation)
}

// LocaleValidator refuses a locale the install doesn't have
type LocaleValidator interface {
	EnsureExists(ctx context.Context, code string) error
}

type Repository interface {
	// List is every translation of the subjects, by subject id, each ordered by locale
	List(ctx context.Context, subject Subject, ids []uuid.UUID) (map[uuid.UUID][]Text, error)
	// Replace saves the subject's whole set in one transaction - a locale left out is removed
	Replace(ctx context.Context, subject Subject, id uuid.UUID, texts []Text) error
	// PaymentMethodID is the row of a provider on a channel - ErrPaymentMethodNotSetUp when it was never enabled there
	PaymentMethodID(ctx context.Context, channelID uuid.UUID, providerSlug string) (uuid.UUID, error)
}
