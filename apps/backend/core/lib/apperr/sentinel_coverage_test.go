package apperr_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr/errscan"
)

// Static sweep across internal/ and lib/: once a package registers ANY sentinel with apperr.RegisterSentinel, every `Err* = errors.New(...)` it declares must be registered too - a forgotten one surfaces as extensions.code = INTERNAL on what should be a typed error, which nothing else catches Packages with zero registrations are exempt: their errors never cross the GraphQL edge (or haven't yet - the first registration in a package opts the whole package in)
func TestSentinelRegistrationCoverage(t *testing.T) {
	tree, err := errscan.Scan("../../internal", "../../lib")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Dirs) < 50 {
		t.Fatalf("scanned only %d package dirs, the roots are wrong", len(tree.Dirs))
	}
	registered := map[string]map[string]bool{} // package dir -> its own sentinels it registers
	for _, r := range tree.Registrations {
		if registered[r.Dir] == nil {
			registered[r.Dir] = map[string]bool{}
		}
		if r.Pkg == "" {
			registered[r.Dir][r.Name] = true
		}
	}
	missing := map[string][]string{}
	for _, s := range tree.Sentinels {
		names, opted := registered[s.Dir]
		if !opted || s.Call != "errors.New" || !strings.HasPrefix(s.Name, "Err") || names[s.Name] {
			continue
		}
		missing[s.Dir] = append(missing[s.Dir], s.Name)
	}
	for dir, names := range missing {
		sort.Strings(names)
		t.Errorf("package %s registers sentinels but misses: %s (add them to its RegisterSentinel init)", dir, strings.Join(names, ", "))
	}
}
