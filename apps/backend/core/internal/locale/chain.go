package locale

import (
	"slices"
	"strings"
)

// Chain is where a locale's wording is looked for, in order: the locale itself, its language ("de" for "de-at"), the channel's default,
// then the install's - the ladder a storefront page reads its content down. Codes come back in their stored spelling, each once, and
// a blank rung is left out, so a caller with no channel or no requested locale passes "" for it
func Chain(requested, channelDefault, installDefault string) []string {
	var chain []string
	add := func(code string) {
		if code = normalizeCode(code); code != "" && !slices.Contains(chain, code) {
			chain = append(chain, code)
		}
	}
	add(requested)
	if language, _, regional := strings.Cut(normalizeCode(requested), "-"); regional {
		add(language)
	}
	add(channelDefault)
	add(installDefault)
	return chain
}
