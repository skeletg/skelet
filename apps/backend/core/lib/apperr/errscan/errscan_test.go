package errscan_test

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr/errscan"
)

func scan(t *testing.T) *errscan.Tree {
	t.Helper()
	tree, err := errscan.Scan("testdata/tree")
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	return tree
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got  %s\n want %s", what, strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
}

func TestScanReadsOnlyHandWrittenSource(t *testing.T) {
	tree := scan(t)
	same(t, "package directories", tree.Dirs, []string{"testdata/tree/lib/apperr", "testdata/tree/other", "testdata/tree/shop"})
	for _, s := range tree.Sites {
		if base := path.Base(s.File); base != "service.go" {
			t.Errorf("a site was read from %s: generated files, tests and testdata below the root are skipped", s.File)
		}
	}
}

func TestScanFindsErrorsBuiltWithoutAClass(t *testing.T) {
	var got []string
	for _, s := range scan(t).Sites {
		if s.Line == 0 || s.Dir != "testdata/tree/shop" {
			t.Errorf("site %+v has no line or the wrong directory", s)
		}
		got = append(got, s.Func+" "+s.Call+" ["+s.Reason+"]")
	}
	same(t, "sites", got, []string{
		"Open errors.New []", // imported as stderrors
		"Open fmt.Errorf []",
		"load fmt.Errorf []", // a format that is not a literal cannot be shown to wrap
		"init errors.New []", // the method, not the package's init
		" errors.New []",     // the function literal in a package-level map
		"boot errors.New [boot only, never inside a request]",
		"boot fmt.Errorf [registration time]",
		"trailing errors.New [this line only]",
		"trailing errors.New []", // the directive above it trails another line
		"stale fmt.Errorf []",    // a directive with no reason speaks for nothing
	})
}

func TestUnclassifiedLeavesOutWhatADirectiveSpeaksFor(t *testing.T) {
	tree := scan(t)
	if got, want := len(tree.Unclassified()), len(tree.Sites)-3; got != want {
		t.Errorf("Unclassified = %d sites, want %d", got, want)
	}
	for _, s := range tree.Unclassified() {
		if s.Reason != "" {
			t.Errorf("%s has a reason and is still listed", s.Pos)
		}
	}
}

func TestScanFindsSentinelsAndHowTheyWereBuilt(t *testing.T) {
	var got []string
	for _, s := range scan(t).Sentinels {
		got = append(got, path.Base(s.Dir)+"."+s.Name+" "+s.Call+" ["+s.Reason+"]")
	}
	same(t, "sentinels", got, []string{
		"shop.ErrGone errors.New []",
		"shop.ErrOdd errors.New []",
		"shop.errQuiet errors.New [never returned to a caller]",
		"shop.ErrBuilt apperr.New []",
		"shop.ErrShort apperr.Conflict []",
		"shop.ErrFmt fmt.Errorf []",
		"other.ErrElsewhere errors.New []",
	})
	for _, s := range scan(t).Sentinels {
		if want := strings.HasPrefix(s.Call, "apperr."); s.Classified() != want {
			t.Errorf("%s: Classified() = %v", s.Name, s.Classified())
		}
	}
}

func TestScanFindsRegistrations(t *testing.T) {
	var got []string
	for _, r := range scan(t).Registrations {
		got = append(got, path.Base(r.Dir)+": "+r.Pkg+"."+r.Name+" "+r.Code+" "+r.Class)
	}
	same(t, "registrations", got, []string{
		"shop: .ErrGone SHOP_GONE ClassNotFound",
		"shop: other.ErrElsewhere OTHER_ELSEWHERE ClassNotFound",
	})
}

// What a code list prints beside each code: the sentence where it is written in place, and for a registration the way to its sentinel's
func TestScanReadsTheMessageACodeIsBuiltWith(t *testing.T) {
	tree := scan(t)
	var got []string
	for _, c := range tree.Codes {
		if path.Base(c.File) == "gate.go" || path.Base(c.File) == "own.go" || c.Code == "" {
			continue
		}
		got = append(got, c.Via+" "+c.Code+": "+c.Message)
	}
	same(t, "messages", got, []string{
		"RegisterSentinel SHOP_GONE: ", // the text is the sentinel's
		"RegisterSentinel OTHER_ELSEWHERE: ",
		"New SHOP_BUILT: built with its class",
		"Conflict CONFLICT: built by a short constructor",
		"New SHOP_CLOSED: the shop is closed",
		"Error{} SHOP_LITERAL: built as a literal",
		"Invalidf INVALID_INPUT: %d is not a quantity",
		"httpx.Refuse SHOP_UPLOAD_TOO_LARGE: the upload is too large",
		"New SHOP_CLOSED: the same code under a second class",
	})

	text := map[string]string{}
	for _, s := range tree.Sentinels {
		text[path.Base(s.Dir)+"."+s.Name] = s.Message
	}
	for name, want := range map[string]string{
		"shop.ErrGone":       "the shop is gone",
		"shop.ErrBuilt":      "built with its class",
		"shop.ErrShort":      "built by a short constructor", // read through the .With that follows it
		"shop.ErrFmt":        "a formatted sentinel",
		"other.ErrElsewhere": "declared here, registered by a neighbour",
	} {
		if text[name] != want {
			t.Errorf("%s: message %q, want %q", name, text[name], want)
		}
	}

	for _, r := range tree.Registrations {
		want := ""
		if r.Pkg == "other" {
			want = "example.test/other"
		}
		if r.PkgPath != want {
			t.Errorf("%s.%s: registered from %q, want %q", r.Pkg, r.Name, r.PkgPath, want)
		}
	}
}

func TestScanFindsEveryCodeWithItsClass(t *testing.T) {
	var got []string
	for _, c := range scan(t).Codes {
		if path.Base(c.File) == "gate.go" || path.Base(c.File) == "own.go" { // the computed codes, the leaks and the library's own codes, read in their own tests
			continue
		}
		got = append(got, path.Base(c.Dir)+" "+c.Via+" "+c.Code+" "+c.Class)
	}
	same(t, "codes", got, []string{
		"shop RegisterSentinel SHOP_GONE ClassNotFound",
		"shop RegisterSentinel OTHER_ELSEWHERE ClassNotFound",
		"shop New SHOP_BUILT ClassConflict",
		"shop Conflict CONFLICT ClassConflict",
		"shop New SHOP_CLOSED ClassConflict", // read through the .Because that follows it
		"shop Error{} SHOP_LITERAL ClassValidation",
		"shop Invalidf INVALID_INPUT ClassValidation",
		"shop New  ", // a code and a class that are not literals: for the gate to refuse
		"shop httpx.Refuse SHOP_UPLOAD_TOO_LARGE ClassValidation", // a handler's refusal, read where it is called
		"other New SHOP_CLOSED ClassValidation",
	})
}

// The codes the library answers with on its own - a request out of time, a dependency that is down - are built inside the package, where
// New and the classes carry no qualifier. They are read there and nowhere else: a bare New in any other package is somebody's own function
func TestScanReadsTheCodesTheLibraryBuildsItself(t *testing.T) {
	var got []string
	for _, c := range scan(t).Codes {
		if path.Base(c.File) == "own.go" {
			got = append(got, path.Base(c.Dir)+" "+c.Via+" "+c.Code+" "+c.Class+": "+c.Message)
		}
	}
	same(t, "the library's own codes", got, []string{"apperr New OWN_SLOW ClassUnavailable: it took too long"})
}

func TestClashesNamesACodeUsedWithTwoClasses(t *testing.T) {
	got := scan(t).Clashes()
	if len(got) != 1 || !strings.HasPrefix(got[0], "SHOP_CLOSED: ") || !strings.Contains(got[0], "ClassConflict at testdata/tree/shop/service.go:") || !strings.Contains(got[0], "ClassValidation at testdata/tree/other/clash.go:") {
		t.Errorf("Clashes = %q", got)
	}
}

func TestStaleNamesADirectiveOnNothingOrWithNoReason(t *testing.T) {
	tree := scan(t)
	var unclassified, got []string
	for _, d := range tree.Directives {
		if path.Base(d.File) != "gate.go" { // gate.go holds the //apperr:codes directives, read in their own test
			unclassified = append(unclassified, d.Reason)
		}
	}
	if len(unclassified) != 6 {
		t.Fatalf("read %d directives, want 6", len(unclassified))
	}
	for _, d := range tree.Stale() {
		if path.Base(d.File) == "gate.go" {
			continue
		}
		got = append(got, "["+d.Reason+"]")
	}
	same(t, "stale directives", got, []string{"[nothing is built below this]", "[]"})
}

// The list a person reads to find input errors that answer as server faults: every place a parser's verdict leaves a function with no class
func TestScanFindsParserErrorsHandedOnWithoutAClass(t *testing.T) {
	var got []string
	for _, p := range scan(t).Parses {
		if p.Line == 0 || p.Dir != "testdata/tree/shop" || path.Base(p.File) != "parse.go" {
			t.Errorf("parse %+v has no line or the wrong file", p)
		}
		how := "wrapped"
		switch {
		case p.Bare:
			how = "bare"
		case p.Sentinel:
			how = "beside a sentinel"
		}
		got = append(got, p.Func+" "+p.Parser+" "+how)
	}
	same(t, "parses", got, []string{
		"quantity strconv.Atoi wrapped",
		"productID uuid.Parse bare",
		"orderID uuid.Parse bare",
		"settings json.Unmarshal beside a sentinel",
		"body json.Decode wrapped",
		"body json.Decode bare", // json.NewDecoder(r).Decode(into), returned straight through
		"token base64.DecodeString wrapped",
		// classified adds none: an error given a class, another error bound to the same name, a swallowed one, a branch that is not the failure
	})
}

// A call whose code is computed says what it can answer with, so the list of codes has no holes: a listed set becomes an entry each, an open one is let through with its reason, and one that says nothing is reported
func TestScanReadsWhatAComputedCodeCanBe(t *testing.T) {
	tree := scan(t)
	var dynamic []string
	for _, c := range tree.Codes {
		if c.Dynamic {
			dynamic = append(dynamic, "["+c.Code+"] "+c.Class)
		}
	}
	same(t, "codes a directive spoke for", dynamic, []string{
		"[SHOP_EMAIL_REQUIRED] ClassValidation",
		"[SHOP_PHONE_REQUIRED] ClassValidation",
		"[] ",          // the plugin's: an open set
		"[SHOP_KIND] ", // a literal code with a computed class, open with no reason - let through here, reported as stale
	})
	var bare []string
	for _, c := range tree.NonLiteral() {
		bare = append(bare, path.Base(c.File)+" ["+c.Code+"] "+c.Class)
	}
	same(t, "computed codes nothing speaks for", bare, []string{
		"gate.go [] ClassConflict", // its directive lists something that is not a code
		"service.go [] ",           // coded(): no directive at all
	})
	var stale []string
	for _, d := range tree.Stale() {
		if path.Base(d.File) == "gate.go" {
			stale = append(stale, fmt.Sprintf("open=%v codes=%v used=%v", d.Open, d.Codes, d.Used))
		}
	}
	same(t, "stale code directives", stale, []string{
		"open=true codes=[] used=true",              // * with no reason
		"open=false codes=[] used=true",             // not a list of codes
		"open=false codes=[SHOP_LISTED] used=false", // on a call whose code is a literal
	})
}

// An error's text in the message of a refusal, which both surfaces answer verbatim
func TestScanFindsAnErrorValueInARefusalsMessage(t *testing.T) {
	var got []string
	for _, l := range scan(t).Leaks {
		if path.Base(l.File) != "gate.go" {
			t.Errorf("a leak was read from %s", l.File)
		}
		got = append(got, l.Call+" "+l.Arg)
	}
	same(t, "leaks", got, []string{
		"Invalidf perr",
		"New parseErr.Error()",
		"Conflict ErrNotFound", // and not errMsg, which is a string
		"WrapClass perr",       // the wrapped error's text is the message
		"NotFoundf err",
		// quiet adds none: through Quote, in Because, in a fault's or an outage's message, wrapped as a fault, and a string named errMsg
	})
}

func TestScanOfAMissingRootFails(t *testing.T) {
	if _, err := errscan.Scan("testdata/no-such-tree"); err == nil {
		t.Fatal("a root that does not exist scanned clean")
	}
}
