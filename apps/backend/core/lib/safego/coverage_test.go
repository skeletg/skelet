package safego_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/safego/goscan"
)

// Every goroutine core starts is recovered: started through safego, or opening with its defer, or saying on its line where its panic is caught.
// A panic in one that is none of these ends the process and every request in flight with it, so a new one fails here, by file and line.
// cmd/ is left out: a command's main is the process, and what it starts it also waits on and exits with
func TestEveryGoroutineCoreStartsIsRecovered(t *testing.T) {
	root := filepath.Join("..", "..") // the module, from lib/safego
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var roots []string
	for _, e := range entries {
		if !e.IsDir() || e.Name() == "cmd" || e.Name() == "tmp" || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		roots = append(roots, filepath.Join(root, e.Name()))
	}
	tree, err := goscan.Scan(roots...)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Sites) < 20 {
		t.Fatalf("only %d goroutine sites found under %v: the scan is not reading the module", len(tree.Sites), roots)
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
