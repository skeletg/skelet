package apperr_test

import (
	"path"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr/errscan"
)

// Every package-level error built with errors.New or fmt.Errorf under internal/, lib/ and graph/ has a code and a class - registered by its own package or by another's - or says in an //apperr:unclassified directive why no request is ever answered with it. One with neither surfaces as INTERNAL on what was meant as a typed refusal, and nothing else catches that.
// A sentinel built with an apperr constructor carries its own and needs neither.
// It used to hold only a package that already registered something, and only a name starting with Err - which left 72 sentinels a request could meet with no class, the lower-case ones and five packages that registered nothing among them
func TestSentinelRegistrationCoverage(t *testing.T) {
	tree, err := errscan.Scan("../../internal", "../../lib", "../../graph")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Dirs) < 50 || len(tree.Sentinels) < 500 {
		t.Fatalf("scanned only %d package dirs and %d sentinels, the roots are wrong", len(tree.Dirs), len(tree.Sentinels))
	}
	own := map[string]bool{}     // "dir.Name": a package registering its own sentinel
	foreign := map[string]bool{} // "pkg.Name": a package registering another's, by the qualifier it wrote
	for _, r := range tree.Registrations {
		if r.Pkg == "" {
			own[r.Dir+"."+r.Name] = true
		} else {
			foreign[r.Pkg+"."+r.Name] = true
		}
	}
	for _, s := range tree.Sentinels {
		if s.Classified() || s.Reason != "" || own[s.Dir+"."+s.Name] || foreign[path.Base(s.Dir)+"."+s.Name] {
			continue
		}
		t.Errorf("%s: %s is built with %s and has no code or class - register it in the package's init with apperr.RegisterSentinel, build it with an apperr constructor, or say with %s <reason> why no request is answered with it",
			s.Pos, s.Name, s.Call, errscan.DirectivePrefix)
	}
}
