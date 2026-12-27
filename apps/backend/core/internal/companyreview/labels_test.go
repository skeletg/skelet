package companyreview

import "testing"

// 3.7: the page's locale, else its language, else the channel's default
func TestAnAspectIsLabelledForThePage(t *testing.T) {
	labels := map[string]string{"en": "Delivery", "de": "Lieferung", "de-at": "Zustellung"}
	for _, tc := range []struct {
		name, locale, channelDefault, want string
	}{
		{"the page's own locale", "de-at", "en", "Zustellung"},
		{"its language when the locale has none", "de-ch", "en", "Lieferung"},
		{"the channel's default when the language has none", "fr", "en", "Delivery"},
		{"the default's language when the default has none", "fr", "en-gb", "Delivery"},
		{"whatever the case of the codes", "DE-AT", "EN", "Zustellung"},
		{"a locale with no region", "de", "en", "Lieferung"},
	} {
		if got := pickLabel(labels, tc.locale, tc.channelDefault); got != tc.want {
			t.Errorf("%s: pickLabel(%q, default %q) = %q, want %q", tc.name, tc.locale, tc.channelDefault, got, tc.want)
		}
	}
}

// A channel whose default locale changed after its aspects were labelled still names them, and the same way each time
func TestAnAspectIsNeverBlankWhileItHasALabel(t *testing.T) {
	labels := map[string]string{"sr": "Dostava", "de": "Lieferung", "it": ""}
	for range 5 {
		if got := pickLabel(labels, "fr", "en"); got != "Lieferung" {
			t.Fatalf("pickLabel with no match = %q, want the first label in code order", got)
		}
	}
	if got := pickLabel(map[string]string{}, "fr", "en"); got != "" {
		t.Errorf("pickLabel of no labels = %q, want blank", got)
	}
	if got := (Aspect{Labels: labels}).Label("sr-latn", "en"); got != "Dostava" {
		t.Errorf("Aspect.Label = %q, want the language's", got)
	}
}
