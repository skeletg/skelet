package locale

import (
	"slices"
	"testing"
)

func TestChain(t *testing.T) {
	for _, c := range []struct {
		name                               string
		requested, channelDefault, install string
		want                               []string
	}{
		{"a regional locale reads its language before any default", "de-at", "en", "fr", []string{"de-at", "de", "en", "fr"}},
		{"a plain language goes straight to the defaults", "de", "fr", "en", []string{"de", "fr", "en"}},
		{"a rung named twice is read once", "de-at", "de", "de", []string{"de-at", "de"}},
		{"the channel's default asked for by name", "en", "en", "en", []string{"en"}},
		{"however it is spelled", " DE-at ", "EN", "", []string{"de-at", "de", "en"}},
		{"no locale asked for", "", "fr", "en", []string{"fr", "en"}},
		{"no channel", "de", "", "en", []string{"de", "en"}},
		{"nothing known", "", "", "", nil},
	} {
		if got := Chain(c.requested, c.channelDefault, c.install); !slices.Equal(got, c.want) {
			t.Errorf("%s: Chain(%q, %q, %q) = %v, want %v", c.name, c.requested, c.channelDefault, c.install, got, c.want)
		}
	}
}
