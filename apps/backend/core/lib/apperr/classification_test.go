package apperr_test

import (
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr/errscan"
)

// Packages that never run inside a request or a job, with why. An error built there is read by an operator at a terminal or stops the process at boot, so a class would say nothing.
// A directory here that builds no unclassified error is itself a finding: the entry has outlived its reason
var exemptFromClassification = map[string]string{
	"internal/pluginmigrate": "plugin migrations run at boot and from the ops CLI, and what fails stops the process or is printed to the operator",
	"internal/datapatch":     "data patches run at boot, before the server listens",
	"lib/migfile":            "reads migration files for the migrator and the CLI",
	"lib/migrate":            "the migrator: runs at boot and from the CLI",
	"lib/envcheck":           "checks the environment at boot and refuses to start",
}

// The classification gate. Everything a request can be answered with says what kind of failure it is; this is what keeps that true as the code changes. It reads the source without type-checking, in well under a second.
//
// It fails on:
//   - an error built in a function body with errors.New, or with fmt.Errorf and no %w. Such an error has no class, so the presenter answers it INTERNAL - "internal error" to a shopper, an Error line and a report to the operator - whatever it was meant to say. Build it with apperr: Invalid for what the caller sent, NotFound, Conflict, Unavailable, Internal for a broken invariant, or apperr.New(code, class, message) when a client has to tell it apart
//   - a directive or an exemption that no longer speaks for anything
//   - a code that is computed and does not say what it can be, which the list of codes could not hold
//   - one code tied to two classes
//   - an error's own text in the message of a refusal, which both surfaces answer verbatim
//
// The ways out all carry a reason: //apperr:unclassified <reason> on the line (or alone on the line above) for an error no request is answered with, //apperr:codes for a computed code, apperr.Quote for a parse error of what the caller sent, and the map above for a whole package
func TestEveryErrorARequestCanMeetIsClassified(t *testing.T) {
	const root = "../../"
	tree, err := errscan.Scan(root+"internal", root+"lib", root+"graph")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Dirs) < 100 || len(tree.Codes) < 1000 {
		t.Fatalf("scanned only %d package directories and %d codes - the roots are wrong, and a gate that reads nothing passes", len(tree.Dirs), len(tree.Codes))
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
		t.Errorf("%s: %s builds an error with no class (in %s) - use an apperr constructor, wrap a cause with %%w, or say with %s <reason> why no request is answered with it",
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
		t.Errorf("one code, two classes - a client that reads the code cannot know which it got: %s", strings.ReplaceAll(clash, root, ""))
	}

	for _, l := range tree.Leaks {
		t.Errorf("%s: apperr.%s puts %s in a message both surfaces answer verbatim - keep it for the log with .Because(%s), or, when it is a parse error of what the caller sent, let it through with apperr.Quote",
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
