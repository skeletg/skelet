package checkouttext

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

type Service struct {
	repo    Repository
	locales LocaleValidator
}

func NewService(repo Repository) *Service { return &Service{repo: repo} }

func (s *Service) SetLocaleValidator(v LocaleValidator) { s.locales = v }

// Translations are every locale's wording of one subject, ordered by locale - what the dashboard edits
func (s *Service) Translations(ctx context.Context, subject Subject, id uuid.UUID) ([]Text, error) {
	all, err := s.repo.List(ctx, subject, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	return all[id], nil
}

// Save replaces a subject's translations with the given set - a locale left out is removed. A translation with nothing in it is refused rather than dropped, so a cleared row reads as the mistake it probably is
func (s *Service) Save(ctx context.Context, subject Subject, id uuid.UUID, texts []Text) ([]Text, error) {
	clean := make([]Text, 0, len(texts))
	for _, t := range texts {
		t = Text{Locale: strings.ToLower(strings.TrimSpace(t.Locale)), Name: strings.TrimSpace(t.Name), Detail: strings.TrimSpace(t.Detail)}
		if subject == ShippingMethod {
			t.Detail = ""
		}
		switch {
		case t.Locale == "":
			return nil, ErrLocaleRequired
		case t.Name == "" && t.Detail == "":
			return nil, ErrEmpty
		case slices.ContainsFunc(clean, func(o Text) bool { return o.Locale == t.Locale }):
			return nil, ErrDuplicateLocale
		}
		if s.locales != nil {
			if err := s.locales.EnsureExists(ctx, t.Locale); err != nil {
				return nil, err
			}
		}
		clean = append(clean, t)
	}
	if err := s.repo.Replace(ctx, subject, id, clean); err != nil {
		return nil, err
	}
	return s.Translations(ctx, subject, id)
}

// In is the subjects' wording in a locale: the locale's own translation, else its language's ("de" for "de-at"). A subject with neither is absent and keeps the wording on its row. Checkout must never fail on a translation, so a failed read is logged and reads as no translation
func (s *Service) In(ctx context.Context, subject Subject, ids []uuid.UUID, locale string) map[uuid.UUID]Text {
	locale = strings.ToLower(strings.TrimSpace(locale))
	if s == nil || locale == "" || len(ids) == 0 {
		return nil
	}
	all, err := s.repo.List(ctx, subject, ids)
	if err != nil {
		applog.From(ctx).Warn("checkout text: translation lookup failed, the untranslated wording is shown", "subject", string(subject), "locale", locale, "err", err)
		return nil
	}
	out := make(map[uuid.UUID]Text, len(all))
	for id, texts := range all {
		if t, ok := pick(texts, locale); ok {
			out[id] = t
		}
	}
	return out
}

// PaymentMethodIn is In for the one payment method a channel and provider name - the order page knows a payment by its provider, not its row
func (s *Service) PaymentMethodIn(ctx context.Context, channelID uuid.UUID, providerSlug, locale string) (Text, bool) {
	if s == nil || strings.TrimSpace(locale) == "" {
		return Text{}, false
	}
	id, err := s.repo.PaymentMethodID(ctx, channelID, providerSlug)
	if err != nil {
		return Text{}, false
	}
	t, ok := s.In(ctx, PaymentMethod, []uuid.UUID{id}, locale)[id]
	return t, ok
}

// PaymentMethodID is the row a channel's payment method translations hang off
func (s *Service) PaymentMethodID(ctx context.Context, channelID uuid.UUID, providerSlug string) (uuid.UUID, error) {
	return s.repo.PaymentMethodID(ctx, channelID, providerSlug)
}

func pick(texts []Text, locale string) (Text, bool) {
	language, _, regional := strings.Cut(locale, "-")
	var fallback *Text
	for i, t := range texts {
		if t.Locale == locale {
			return t, true
		}
		if regional && t.Locale == language {
			fallback = &texts[i]
		}
	}
	if fallback != nil {
		return *fallback, true
	}
	return Text{}, false
}

// Or is the translated wording when there is some, else the row's own
func Or(translated, own string) string {
	if translated != "" {
		return translated
	}
	return own
}
