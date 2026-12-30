package errscan_test

import (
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
	same(t, "package directories", tree.Dirs, []string{"testdata/tree/other", "testdata/tree/shop"})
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

func TestScanFindsEveryCodeWithItsClass(t *testing.T) {
	var got []string
	for _, c := range scan(t).Codes {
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
		"other New SHOP_CLOSED ClassValidation",
	})
}

func TestClashesNamesACodeUsedWithTwoClasses(t *testing.T) {
	got := scan(t).Clashes()
	if len(got) != 1 || !strings.HasPrefix(got[0], "SHOP_CLOSED: ") || !strings.Contains(got[0], "ClassConflict at testdata/tree/shop/service.go:") || !strings.Contains(got[0], "ClassValidation at testdata/tree/other/clash.go:") {
		t.Errorf("Clashes = %q", got)
	}
}

func TestStaleNamesADirectiveOnNothingOrWithNoReason(t *testing.T) {
	tree := scan(t)
	if len(tree.Directives) != 6 {
		t.Fatalf("read %d directives, want 6", len(tree.Directives))
	}
	var got []string
	for _, d := range tree.Stale() {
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

func TestScanOfAMissingRootFails(t *testing.T) {
	if _, err := errscan.Scan("testdata/no-such-tree"); err == nil {
		t.Fatal("a root that does not exist scanned clean")
	}
}
