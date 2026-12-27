package checkouttext

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
)

type memRepo struct {
	texts map[uuid.UUID][]Text
	fail  error
}

func (m *memRepo) List(_ context.Context, _ Subject, ids []uuid.UUID) (map[uuid.UUID][]Text, error) {
	if m.fail != nil {
		return nil, m.fail
	}
	out := map[uuid.UUID][]Text{}
	for _, id := range ids {
		if t, ok := m.texts[id]; ok {
			out[id] = t
		}
	}
	return out, nil
}

func (m *memRepo) Replace(_ context.Context, _ Subject, id uuid.UUID, texts []Text) error {
	m.texts[id] = texts
	return nil
}

func (m *memRepo) PaymentMethodID(context.Context, uuid.UUID, string) (uuid.UUID, error) {
	return uuid.Nil, ErrPaymentMethodNotSetUp
}

type knownLocales []string

func (k knownLocales) EnsureExists(_ context.Context, code string) error {
	if slices.Contains(k, code) {
		return nil
	}
	return errors.New("no such locale")
}

func TestInPicksTheLocaleThenItsLanguage(t *testing.T) {
	plain, regional, none := uuid.New(), uuid.New(), uuid.New()
	s := NewService(&memRepo{texts: map[uuid.UUID][]Text{
		plain:    {{Locale: "de", Name: "Lieferung"}, {Locale: "fr", Name: "Livraison"}},
		regional: {{Locale: "de", Name: "Lieferung"}, {Locale: "de-at", Name: "Zustellung"}},
	}})
	ids := []uuid.UUID{plain, regional, none}

	got := s.In(context.Background(), DeliveryOption, ids, "de-AT")
	if got[plain].Name != "Lieferung" {
		t.Errorf("de-at with only a de translation reads %q, want the language's", got[plain].Name)
	}
	if got[regional].Name != "Zustellung" {
		t.Errorf("de-at with its own translation reads %q", got[regional].Name)
	}
	if _, ok := got[none]; ok {
		t.Error("a subject with no translation is present")
	}
	if got := s.In(context.Background(), DeliveryOption, ids, "de"); got[regional].Name != "Lieferung" {
		t.Errorf("de reads the regional wording %q", got[regional].Name)
	}
	if got := s.In(context.Background(), DeliveryOption, ids, "it"); len(got) != 0 {
		t.Errorf("a locale nothing is translated into reads %v", got)
	}
	if got := s.In(context.Background(), DeliveryOption, ids, ""); got != nil {
		t.Errorf("no locale reads %v", got)
	}
}

// Checkout reads these on every render - a database hiccup must cost the translation, never the checkout
func TestInSurvivesAFailedRead(t *testing.T) {
	s := NewService(&memRepo{fail: errors.New("connection reset")})
	if got := s.In(context.Background(), ShippingMethod, []uuid.UUID{uuid.New()}, "de"); len(got) != 0 {
		t.Errorf("a failed read gave %v", got)
	}
	var missing *Service
	if got := missing.In(context.Background(), ShippingMethod, []uuid.UUID{uuid.New()}, "de"); got != nil {
		t.Errorf("an unwired service gave %v", got)
	}
}

func TestSaveNormalizesAndRefuses(t *testing.T) {
	repo := &memRepo{texts: map[uuid.UUID][]Text{}}
	s := NewService(repo)
	s.SetLocaleValidator(knownLocales{"de", "fr"})
	id := uuid.New()
	ctx := context.Background()

	saved, err := s.Save(ctx, ShippingMethod, id, []Text{{Locale: " DE ", Name: " Standardversand ", Detail: "a method has no detail"}})
	if err != nil {
		t.Fatalf("save: %v", err)
	}
	if len(saved) != 1 || saved[0] != (Text{Locale: "de", Name: "Standardversand"}) {
		t.Errorf("saved %+v, want the locale lowered, the name trimmed and no detail on a shipping method", saved)
	}

	for name, tc := range map[string]struct {
		texts []Text
		want  error
	}{
		"no locale":      {[]Text{{Name: "x"}}, ErrLocaleRequired},
		"nothing in it":  {[]Text{{Locale: "de", Name: "  "}}, ErrEmpty},
		"a locale twice": {[]Text{{Locale: "de", Name: "a"}, {Locale: "DE", Name: "b"}}, ErrDuplicateLocale},
	} {
		if _, err := s.Save(ctx, DeliveryOption, id, tc.texts); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	if _, err := s.Save(ctx, DeliveryOption, id, []Text{{Locale: "xx", Name: "x"}}); err == nil {
		t.Error("an unknown locale was saved")
	}
	if got := repo.texts[id]; len(got) != 1 || got[0].Name != "Standardversand" {
		t.Errorf("a refused save changed what is stored: %+v", got)
	}

	// Saving the empty set clears the subject
	if saved, err := s.Save(ctx, ShippingMethod, id, nil); err != nil || len(saved) != 0 {
		t.Errorf("clearing: %v, %+v", err, saved)
	}
}
