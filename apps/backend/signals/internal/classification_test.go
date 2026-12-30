package internal_test

import (
	"path"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr/errscan"
)

// Packages that never run inside a call or a job, with why. An error built there is read by an operator at a terminal or stops the process at boot, so a class would say nothing.
// A directory here that builds no unclassified error is itself a finding: the entry has outlived its reason
var exemptFromClassification = map[string]string{
	"boot":        "wires the process: what fails here stops it at boot, in front of an operator",
	"signalsboot": "builds the spine stack at boot, before anything is served",
	"chtest":      "the ClickHouse test harness: its errors are a test's to read",
}

// The suite's half of the classification gate - core's is lib/apperr/classification_test.go, and the rules are the same. Everything a call over the contract, a beacon or a job can end in says what kind
// of failure it is, by a sentinel or a type; nothing downstream has to read its wording to decide what the caller is told.
//
// It fails on:
//   - an error built in a function body with errors.New, or with fmt.Errorf and no %w. Such an error has no class, so grpcErr answers it INTERNAL - "internal error" to the admin, an Error line to the operator - whatever it was meant to say.
//   - a directive or an exemption that no longer speaks for anything
//   - a code that is computed and does not say what it can be
//   - one code tied to two classes
//   - an error's own text in the message of a refusal, which is answered verbatim
//
// The ways out all carry a reason: //apperr:unclassified <reason> on the line (or alone on the line above) for an error no call is answered with, //apperr:codes for a computed code, apperr.Quote for a parse error of what the caller sent, and the map above
func TestEveryErrorACallCanMeetIsClassified(t *testing.T) {
	const root = "./"
	tree, err := errscan.Scan(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Dirs) < 25 {
		t.Fatalf("scanned only %d package directories - the root is wrong, and a gate that reads nothing passes", len(tree.Dirs))
	}
	at := func(file string, line int) string { return strings.TrimPrefix(file, root) + ":" + strconv.Itoa(line) }
	exempt := func(dir string) (string, bool) {
		dir = strings.TrimPrefix(dir, root)
		for prefix := range exemptFromClassification {
			if dir == prefix || strings.HasPrefix(dir, prefix+"/") {
				return prefix, true
			}
		}
		return "", false
	}

	spared := map[string]int{}
	for _, s := range tree.Unclassified() {
		if prefix, ok := exempt(s.Dir); ok {
			spared[prefix]++
			continue
		}
		t.Errorf("%s: %s builds an error with no class (in %s) - use an apperr constructor, wrap a cause with %%w, or say with %s <reason> why no call is answered with it",
			at(s.File, s.Line), s.Call, s.Func, errscan.DirectivePrefix)
	}
	for prefix := range exemptFromClassification {
		if spared[prefix] == 0 {
			t.Errorf("%s is exempt from classification and builds no unclassified error - take it off the list", prefix)
		}
	}

	for _, d := range tree.Stale() {
		switch {
		case !d.Used:
			t.Errorf("%s: this directive sits on no error it could speak for - remove it", at(d.File, d.Line))
		default:
			t.Errorf("%s: this directive says nothing - %s needs a reason, %s a list of codes or * and a reason", at(d.File, d.Line), errscan.DirectivePrefix, errscan.CodesPrefix)
		}
	}

	for _, c := range tree.NonLiteral() {
		via := "apperr." + c.Via
		if strings.Contains(c.Via, ".") { // read at a call outside apperr, which names its own package
			via = c.Via
		}
		t.Errorf("%s: %s with a code or a class that is computed - write them as literals, or name what the call can answer with: %s CODE_ONE CODE_TWO, or %s * <why nobody can list them>",
			at(c.File, c.Line), via, errscan.CodesPrefix, errscan.CodesPrefix)
	}
	for _, clash := range tree.Clashes() {
		t.Errorf("one code, two classes - a caller that reads the code cannot know which it got: %s", strings.ReplaceAll(clash, root, ""))
	}

	for _, l := range tree.Leaks {
		t.Errorf("%s: apperr.%s puts %s in a message that is answered verbatim - keep it for the log with .Because(%s), or, when it is a parse error of what the caller sent, let it through with apperr.Quote",
			at(l.File, l.Line), l.Call, l.Arg, strings.TrimSuffix(l.Arg, ".Error()"))
	}

	// What the gate lets through, so a growing pile of excuses is seen in review: go test -v prints it
	reasons := map[string]int{}
	for _, s := range tree.Sites {
		if s.Reason != "" {
			reasons[strings.TrimPrefix(s.Dir, root)]++
		}
	}
	dirs := make([]string, 0, len(reasons))
	for d := range reasons {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	for _, d := range dirs {
		t.Logf("%3d let through by directive in %s", reasons[d], d)
	}
	for prefix, n := range spared {
		t.Logf("%3d let through in %s: %s", n, prefix, exemptFromClassification[prefix])
	}
}

// Every package-level error the suite builds with errors.New or fmt.Errorf has a code and a class - registered in its package's init - or says in an //apperr:unclassified directive why no call is ever
// answered with it. A sentinel built with an apperr constructor carries its own and needs neither. This is what lets grpcErr map a sentinel by its class and never by its text
func TestSentinelRegistrationCoverage(t *testing.T) {
	tree, err := errscan.Scan(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Dirs) < 25 || len(tree.Sentinels) < 30 {
		t.Fatalf("scanned only %d package dirs and %d sentinels, the root is wrong", len(tree.Dirs), len(tree.Sentinels))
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
		t.Errorf("%s: %s is built with %s and has no code or class - register it in the package's init with apperr.RegisterSentinel, build it with an apperr constructor, or say with %s <reason> why no call is answered with it",
			s.Pos, s.Name, s.Call, errscan.DirectivePrefix)
	}
}
