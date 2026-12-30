package internal_test

import (
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/safego/goscan"
)

// The suite's half of the goroutine gate - core's is lib/safego/coverage_test.go, and the rule is the same. Every goroutine the suite starts is recovered:
// started through safego.Go, or opening with its defer, or saying on its line where its panic is caught. A panic in one that is none of these ends the
// process, and with it every call, beacon and send in flight. The commands under cmd/ are not read: a main is the process, and waits on what it starts
func TestEveryGoroutineTheSuiteStartsIsRecovered(t *testing.T) {
	tree, err := goscan.Scan(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Sites) < 4 {
		t.Fatalf("only %d goroutine sites found: the scan is not reading the suite", len(tree.Sites))
	}
	for _, s := range tree.Uncovered() {
		t.Errorf("%s: %s in %s starts %s with no recovery. Start it through safego.Go, open its function with `defer safego.Recover(ctx, \"...\")`, "+
			"or say where its panic is caught with //safego:recovered <where>", s.Pos, s.Kind, s.Func, s.Starts)
	}
	for _, d := range tree.Stray() {
		if d.Reason == "" {
			t.Errorf("%s: //safego:recovered says nothing of where the panic is caught", d.Pos)
			continue
		}
		t.Errorf("%s: //safego:recovered sits on no goroutine: it belongs on the line that starts one, or alone on the line above", d.Pos)
	}
}
