package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/skeletg/skelet/apps/backend/core/graph/front"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr/errscan"
)

// docs/errors.md's table of every code, and the storefront's copy of the shopper list. Unlike the three registries
// above, codes are not registered anywhere at run time: a code is wherever an error is built. So this target reads the
// source, with the scanner the classification gates are written on - which is also why a code computed with no
// //apperr:codes directive cannot be listed, and why the gate refuses one

const backendModules = "github.com/skeletg/skelet/apps/backend/"

// The apperr.Class* identifier the scanner reads, to the class a client is sent
var classNames = map[string]string{
	"ClassNotFound":    apperr.ClassNotFound.String(),
	"ClassConflict":    apperr.ClassConflict.String(),
	"ClassValidation":  apperr.ClassValidation.String(),
	"ClassAuth":        apperr.ClassAuth.String(),
	"ClassForbidden":   apperr.ClassForbidden.String(),
	"ClassInternal":    apperr.ClassInternal.String(),
	"ClassUnavailable": apperr.ClassUnavailable.String(),
	"ClassRateLimited": apperr.ClassRateLimited.String(),
}

type codeRow struct {
	code     string
	classes  []string
	messages []string
	admin    bool // a package the admin resolvers can reach declares it
	front    bool // a package the storefront resolvers can reach declares it
	signals  bool // the Signals suite declares it
	shopper  bool
	declared []string // package directories under apps/backend, "core/internal/cart"
}

// errorCodes reads every code the two backend modules can answer with. root is the repository
func errorCodes(root string) ([]codeRow, error) {
	return errorCodesIn(filepath.Join(root, "apps", "backend"))
}

// errorCodesIn is errorCodes for the directory the backend's modules sit in side by side, wherever that is: the scan needs nothing above it
func errorCodesIn(dir string) ([]codeRow, error) {
	backend := path.Clean(filepath.ToSlash(dir))
	tree, err := errscan.Scan(backend+"/core/internal", backend+"/core/lib", backend+"/core/graph", backend+"/signals/internal")
	if err != nil {
		return nil, err
	}
	rel := func(dir string) string { return strings.TrimPrefix(path.Clean(dir), backend+"/") }

	adminReach, err := reach(backend, "core/graph/admin")
	if err != nil {
		return nil, err
	}
	frontReach, err := reach(backend, "core/graph/front")
	if err != nil {
		return nil, err
	}

	// A registration's text is its sentinel's, which may be another package's
	sentinelText := map[string]string{}
	for _, s := range tree.Sentinels {
		sentinelText[rel(s.Dir)+"."+s.Name] = s.Message
	}
	registered := map[errscan.Pos]errscan.Registration{}
	for _, r := range tree.Registrations {
		registered[r.Pos] = r
	}

	shopper := map[string]bool{}
	for _, c := range front.ShopperCodes() {
		shopper[c] = true
	}

	byCode := map[string]*codeRow{}
	for _, c := range tree.Codes {
		if c.Code == "" { // an open set: its directive says why it cannot be listed
			continue
		}
		row := byCode[c.Code]
		if row == nil {
			row = &codeRow{code: c.Code, shopper: shopper[c.Code]}
			byCode[c.Code] = row
		}
		dir := rel(c.Dir)
		row.declared = append(row.declared, dir)
		if name, ok := classNames[c.Class]; ok {
			row.classes = append(row.classes, name)
		}
		message := c.Message
		if r, ok := registered[c.Pos]; ok && c.Via == "RegisterSentinel" {
			owner := dir
			if r.PkgPath != "" {
				owner = strings.TrimPrefix(r.PkgPath, backendModules)
			}
			message = sentinelText[owner+"."+r.Name]
		}
		if message != "" {
			row.messages = append(row.messages, message)
		}
		switch {
		case strings.HasPrefix(dir, "signals/"):
			row.signals = true
		default:
			row.admin = row.admin || adminReach[dir]
			row.front = row.front || frontReach[dir]
		}
	}

	rows := make([]codeRow, 0, len(byCode))
	for _, row := range byCode {
		row.classes = distinct(row.classes)
		row.messages = distinct(row.messages)
		row.declared = distinct(row.declared)
		rows = append(rows, *row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].code < rows[j].code })

	for code := range shopper {
		if byCode[code] == nil {
			return nil, fmt.Errorf("%s is on the shopper list and nothing declares it - graph/front's own test says the same", code)
		}
	}
	return rows, nil
}

// reach is every package directory a package imports, directly or through another, itself included - read from the
// import lines alone, so it is what can be reached and not what is: most of core is in reach of both resolver trees
func reach(backend, from string) (map[string]bool, error) {
	imports := map[string][]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(filepath.FromSlash(backend), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); name == "testdata" || name == "node_modules" || (strings.HasPrefix(name, ".") && name != ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		dir := strings.TrimPrefix(path.Dir(filepath.ToSlash(p)), backend+"/")
		for _, imp := range f.Imports {
			target, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if inside, ok := strings.CutPrefix(target, backendModules); ok {
				imports[dir] = append(imports[dir], inside)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(imports[from]) == 0 {
		return nil, fmt.Errorf("%s imports nothing of the backend - the package moved, or the walk is not reading it", from)
	}
	seen := map[string]bool{from: true}
	queue := []string{from}
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]
		for _, next := range imports[dir] {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return seen, nil
}

func renderErrorCodes(root string) (string, int, error) {
	rows, err := errorCodes(root)
	if err != nil {
		return "", 0, err
	}
	if len(rows) < 500 {
		return "", 0, fmt.Errorf("the scan found %d codes - it is not reading the tree it was pointed at", len(rows))
	}
	worded := 0
	for _, r := range rows {
		if r.shopper {
			worded++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d codes, %d of them on the shopper list.\n\n", len(rows), worded)
	b.WriteString("| Code | Class | Message | Can answer | Shopper | Declared in |\n|---|---|---|---|---|---|\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %s | %s |\n", r.code, classCell(r.classes), messageCell(r.messages), surfaceCell(r), yes(r.shopper), declaredCell(r.declared))
	}
	return strings.TrimRight(b.String(), "\n"), len(rows), nil
}

func classCell(classes []string) string {
	if len(classes) == 0 {
		return "computed"
	}
	return strings.Join(classes, ", ")
}

// A code built in one place has one sentence. The shared ones - INVALID_INPUT, NOT_FOUND - have one per place they
// are returned from, and the sentence is then what tells them apart, so the table counts them and prints none
func messageCell(messages []string) string {
	switch n := len(messages); {
	case n == 0: // built from something other than a string written in place
		return "computed"
	case n <= 3:
		cells := make([]string, n)
		for i, m := range messages {
			cells[i] = cell(m)
		}
		return strings.Join(cells, "<br>")
	default:
		return fmt.Sprintf("one of %d sentences, by where it is returned", n)
	}
}

func surfaceCell(r codeRow) string {
	var on []string
	if r.admin {
		on = append(on, "admin")
	}
	if r.front {
		on = append(on, "storefront")
	}
	if r.signals {
		on = append(on, "Signals")
	}
	if len(on) == 0 {
		return "an endpoint or a job"
	}
	return strings.Join(on, ", ")
}

func declaredCell(dirs []string) string {
	if len(dirs) > 3 {
		return fmt.Sprintf("%d packages", len(dirs))
	}
	cells := make([]string, len(dirs))
	for i, d := range dirs {
		cells[i] = "`" + d + "`"
	}
	return strings.Join(cells, ", ")
}

func yes(v bool) string {
	if v {
		return "yes"
	}
	return ""
}

// A message is a Go string: it can hold a pipe, an angle bracket or a line break, none of which a table cell survives
func cell(s string) string {
	s = strings.ReplaceAll(oneLine(s), "<", "&lt;")
	return strings.ReplaceAll(s, ">", "&gt;")
}

func distinct(in []string) []string {
	out := slices.Clone(in)
	sort.Strings(out)
	return slices.Compact(out)
}

// The storefront's copy of the shopper list. It is TypeScript and not a table in a doc because the storefront holds
// its messages to it: a template's tests fail on a code here that has no sentence in a language it ships
const shopperCodesFile = "packages/storefront-core/errors/codes.gen.ts"

func shopperCodesSource() string {
	var b strings.Builder
	b.WriteString("// Code generated by cmd/docsref via skelet gen. DO NOT EDIT.\n//\n")
	b.WriteString("// The codes the backend expects a storefront to word, from apps/backend/core/graph/front/shopper_codes.go. A refusal\n")
	b.WriteString("// with any other code is shown in the backend's own words\n")
	b.WriteString("export const SHOPPER_CODES = [\n")
	for _, c := range front.ShopperCodes() {
		fmt.Fprintf(&b, "  %q,\n", c)
	}
	b.WriteString("] as const;\n\nexport type ShopperCode = (typeof SHOPPER_CODES)[number];\n")
	return b.String()
}

func writeShopperCodes(root string) error {
	target := filepath.Join(root, filepath.FromSlash(shopperCodesFile))
	want := shopperCodesSource()
	if existing, err := os.ReadFile(target); err == nil && string(existing) == want {
		fmt.Printf("docsref: %s already current (%d entries)\n", target, len(front.ShopperCodes()))
		return nil
	}
	if err := os.WriteFile(target, []byte(want), 0o644); err != nil {
		return err
	}
	fmt.Printf("docsref: wrote %d entries into %s\n", len(front.ShopperCodes()), target)
	return nil
}
