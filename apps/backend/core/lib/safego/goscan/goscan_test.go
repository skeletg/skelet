package goscan

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func scanFixtures(t *testing.T) *Tree {
	t.Helper()
	tree, err := Scan("testdata/src")
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func describe(sites []Site) []string {
	out := make([]string, 0, len(sites))
	for _, s := range sites {
		state := "UNCOVERED"
		switch {
		case s.Recovered:
			state = "recovered"
		case s.Where != "":
			state = "directive: " + s.Where
		}
		out = append(out, fmt.Sprintf("%s:%d %s in %s starts %s - %s", s.File[strings.LastIndex(s.File, "/")+1:], s.Line, s.Kind, s.Func, s.Starts, state))
	}
	return out
}

// Every way a goroutine starts in the fixtures, and what the scan says of each
func TestEveryPlaceAGoroutineStartsIsListedWithWhetherItIsRecovered(t *testing.T) {
	got := describe(scanFixtures(t).Sites)
	want := []string{
		"aliased.go:12 .Go in aliased starts safego.Go - recovered",
		"aliased.go:13 go in aliased starts func literal - recovered",
		"aliased.go:16 time.AfterFunc in aliased starts func literal - UNCOVERED",
		"nosafego.go:12 go in lookalike starts func literal - UNCOVERED",
		"sites.go:19 .Go in service.Start starts safego.Go - recovered",
		"sites.go:21 go in service.Start starts func literal - recovered",
		"sites.go:26 go in service.Start starts func literal - recovered",
		"sites.go:32 go in service.Start starts func literal - recovered",
		"sites.go:41 go in service.Start starts func literal - UNCOVERED",
		"sites.go:45 go in service.Start starts func literal - UNCOVERED",
		"sites.go:50 go in service.Start starts func literal - UNCOVERED",
		"sites.go:55 go in service.Start starts s.run - UNCOVERED",
		"sites.go:57 go in service.Start starts s.run - directive: run recovers each pass itself",
		"sites.go:60 go in service.Start starts func literal - directive: only waits on the context",
		"sites.go:67 .Go in groups starts func literal - recovered",
		"sites.go:71 .Go in groups starts func literal - UNCOVERED",
		"sites.go:75 .Go in groups starts func literal - UNCOVERED",
		"sites.go:76 .Go in groups starts work(...) - directive: work returns a function that recovers",
		"sites.go:77 .Go in groups starts func literal - recovered",
		"sites.go:85 time.AfterFunc in timers starts func literal - recovered",
		"sites.go:89 time.AfterFunc in timers starts func literal - UNCOVERED",
		"sites.go:90 time.AfterFunc in timers starts s.flush - UNCOVERED",
		"sites.go:102 go in stray starts func literal - UNCOVERED",
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("sites:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestUncoveredIsWhatAGateFailsOn(t *testing.T) {
	tree := scanFixtures(t)
	var lines []string
	for _, s := range tree.Uncovered() {
		if s.Covered() {
			t.Errorf("%s is listed as uncovered and says it is covered", s.Pos)
		}
		lines = append(lines, s.String())
	}
	if len(lines) != 11 {
		t.Errorf("%d uncovered sites, want 11:\n  %s", len(lines), strings.Join(lines, "\n  "))
	}
}

// A directive on a line with no goroutine holds nothing up, and neither does one that does not say where the panic is caught
func TestADirectiveOnNoGoroutineOrWithNoReasonIsStray(t *testing.T) {
	var got []string
	for _, d := range scanFixtures(t).Stray() {
		got = append(got, fmt.Sprintf("%d used=%v reason=%q", d.Line, d.Used, d.Reason))
	}
	want := []string{
		`99 used=false reason="there is no goroutine on the line below"`,
		`102 used=true reason=""`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("stray directives:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func TestTestsGeneratedFilesAndNestedTestdataAreNotRead(t *testing.T) {
	for _, s := range scanFixtures(t).Sites {
		if strings.HasSuffix(s.File, "_test.go") || strings.HasSuffix(s.File, "gen.go") {
			t.Errorf("read %s", s.Pos)
		}
	}
	// The package's own directory: its testdata is below the root, so the fixtures stay out of a scan of the code
	tree, err := Scan(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range tree.Sites {
		t.Errorf("the scanner has a goroutine of its own, or read its fixtures: %s", s.Pos)
	}
}
