// Package goscan finds every place the Go source starts a goroutine, and says for each whether a panic there is recovered.
// It is what holds lib/safego's rule: the coverage tests run it over a module and fail on a site that is not.
//
// A site is a `go` statement, a call of a method named Go that is handed a function (an errgroup, a sync.WaitGroup, safego.Go itself), or time.AfterFunc.
// It is recovered when
//   - it is safego.Go, which recovers what it starts
//   - the function it starts is written there and opens with its defers, one of which is `defer safego.Recover(...)` or a deferred function that calls safego.Caught
//   - or it carries `//safego:recovered <where>`, on its own line or the line above: the panic is caught somewhere this scan cannot see - the function it names
//     recovers, or it only waits on a channel - and the directive says where
//
// The scan reads syntax only, no types: it cannot follow `go s.run(ctx)` into run, which is what the directive is for.
// A directive that sits on no site, or gives no reason, is reported too: a claim about nothing is a claim nobody checks
package goscan

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// The import path of the package whose Recover and Caught count
	safegoPath = "github.com/skeletg/skelet/apps/backend/core/lib/safego"
	directive  = "//safego:recovered"
)

type Pos struct {
	File string
	Line int
}

func (p Pos) String() string { return p.File + ":" + strconv.Itoa(p.Line) }

// A Site is one place a goroutine starts
type Site struct {
	Pos
	Kind      string // "go", ".Go" or "time.AfterFunc"
	Func      string // the enclosing function or method
	Starts    string // what it starts, as written: "func literal", "s.run", "safego.Go"
	Recovered bool   // by safego.Go, or by the defers its own function opens with
	Where     string // the directive's reason, when one speaks for the site
}

// Covered reports whether a panic at the site is accounted for
func (s Site) Covered() bool { return s.Recovered || s.Where != "" }

type Directive struct {
	Pos
	Reason string
	Used   bool // a site sits on its line, or on the line below when the directive has its line to itself
	alone  bool
}

type Tree struct {
	Sites      []Site
	Directives []Directive
}

// Uncovered lists the sites where a panic would end the process, as far as this scan can see
func (t *Tree) Uncovered() []Site {
	var out []Site
	for _, s := range t.Sites {
		if !s.Covered() {
			out = append(out, s)
		}
	}
	return out
}

// Stray lists the directives that hold nothing up: on no site, or with no reason given
func (t *Tree) Stray() []Directive {
	var out []Directive
	for _, d := range t.Directives {
		if !d.Used || d.Reason == "" {
			out = append(out, d)
		}
	}
	return out
}

// Scan reads every Go file under the roots except tests, generated files and testdata directories below a root
func Scan(roots ...string) (*Tree, error) {
	t := &Tree{}
	fset := token.NewFileSet()
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "testdata" && p != root {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if isGenerated(src) {
				return nil
			}
			f, err := parser.ParseFile(fset, p, src, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				return fmt.Errorf("goscan: %w", err)
			}
			t.readFile(fset, filepath.ToSlash(p), f, src)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return t, nil
}

// The standard marker (https://go.dev/s/generatedcode), which gqlgen, sqlc and protoc all write before the package clause
func isGenerated(src []byte) bool {
	for line := range strings.Lines(string(src)) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "// Code generated ") && strings.HasSuffix(line, " DO NOT EDIT.") {
			return true
		}
		if strings.HasPrefix(line, "package ") {
			return false
		}
	}
	return false
}

type fileScan struct {
	fset   *token.FileSet
	file   string
	safego string // the name safego is imported under, "" when it is not; "." inside the package itself
	time   string // the name the time package is imported under
	sites  []Site
}

func (t *Tree) readFile(fset *token.FileSet, file string, f *ast.File, src []byte) {
	s := &fileScan{fset: fset, file: file}
	if f.Name.Name == "safego" {
		s.safego = "."
	}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil { // the parser took it, so it is a string literal; a path that will not unquote names nothing this scan looks for
			continue
		}
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		switch path {
		case safegoPath:
			s.safego = name
		case "time":
			s.time = name
		}
	}
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok {
			s.walk(decl, "")
			continue
		}
		s.walk(fn, funcName(fn))
	}

	lines := strings.Split(string(src), "\n")
	var dirs []Directive
	for _, group := range f.Comments {
		for _, c := range group.List {
			if !strings.HasPrefix(c.Text, directive) {
				continue
			}
			rest := c.Text[len(directive):]
			if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
				continue // //safego:recoveredsomething is not this directive
			}
			pos := fset.Position(c.Pos())
			alone := pos.Line-1 < len(lines) && strings.TrimSpace(lines[pos.Line-1][:pos.Column-1]) == ""
			dirs = append(dirs, Directive{Pos: Pos{file, pos.Line}, Reason: strings.TrimSpace(rest), alone: alone})
		}
	}
	for i := range s.sites {
		site := &s.sites[i]
		for j := range dirs {
			d := &dirs[j]
			if d.Line == site.Line || (d.alone && d.Line == site.Line-1) {
				d.Used = true
				site.Where = d.Reason
			}
		}
	}
	t.Sites = append(t.Sites, s.sites...)
	t.Directives = append(t.Directives, dirs...)
}

func funcName(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	recv := fn.Recv.List[0].Type
	if star, ok := recv.(*ast.StarExpr); ok {
		recv = star.X
	}
	if idx, ok := recv.(*ast.IndexExpr); ok { // a generic receiver
		recv = idx.X
	}
	if id, ok := recv.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}

func (s *fileScan) walk(root ast.Node, fn string) {
	ast.Inspect(root, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.GoStmt:
			s.site(v.Pos(), "go", fn, v.Call.Fun)
		case *ast.CallExpr:
			sel, ok := v.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch {
			case s.isPkg(sel.X, s.time) && sel.Sel.Name == "AfterFunc" && len(v.Args) == 2:
				s.site(v.Pos(), "time.AfterFunc", fn, v.Args[1])
			case sel.Sel.Name == "Go" && s.isPkg(sel.X, s.safego):
				s.sites = append(s.sites, Site{Pos: s.pos(v.Pos()), Kind: ".Go", Func: fn, Starts: "safego.Go", Recovered: true})
			case sel.Sel.Name == "Go" && len(v.Args) == 1 && startable(v.Args[0]):
				s.site(v.Pos(), ".Go", fn, v.Args[0])
			}
		}
		return true
	})
}

// What a group's Go can be handed and this scan can call a function: one written there, or one named. A call's result (g.Go(work(x))) is a function too, and reads as named
func startable(arg ast.Expr) bool {
	switch arg.(type) {
	case *ast.FuncLit, *ast.Ident, *ast.SelectorExpr, *ast.CallExpr:
		return true
	}
	return false
}

func (s *fileScan) isPkg(x ast.Expr, name string) bool {
	id, ok := x.(*ast.Ident)
	return ok && name != "" && name != "." && id.Name == name
}

func (s *fileScan) pos(p token.Pos) Pos { return Pos{s.file, s.fset.Position(p).Line} }

func (s *fileScan) site(at token.Pos, kind, fn string, started ast.Expr) {
	site := Site{Pos: s.pos(at), Kind: kind, Func: fn, Starts: written(started)}
	if lit, ok := started.(*ast.FuncLit); ok {
		site.Starts = "func literal"
		site.Recovered = s.opensRecovered(lit.Body)
	}
	s.sites = append(s.sites, site)
}

// Whether a function body opens with its defers and one of them stops a panic: `defer safego.Recover(...)`, or a deferred function literal that calls safego.Caught.
// A defer further down does not count - the lines above it run with no recover
func (s *fileScan) opensRecovered(body *ast.BlockStmt) bool {
	for _, stmt := range body.List {
		d, ok := stmt.(*ast.DeferStmt)
		if !ok {
			return false
		}
		if s.isSafego(d.Call.Fun, "Recover") {
			return true
		}
		if lit, ok := d.Call.Fun.(*ast.FuncLit); ok && s.calls(lit.Body, "Caught") {
			return true
		}
	}
	return false
}

func (s *fileScan) isSafego(fun ast.Expr, name string) bool {
	switch v := fun.(type) {
	case *ast.SelectorExpr:
		return v.Sel.Name == name && s.isPkg(v.X, s.safego)
	case *ast.Ident:
		return s.safego == "." && v.Name == name // inside safego itself
	}
	return false
}

func (s *fileScan) calls(body *ast.BlockStmt, name string) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && s.isSafego(call.Fun, name) {
			found = true
		}
		return !found
	})
	return found
}

func written(x ast.Expr) string {
	switch v := x.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return written(v.X) + "." + v.Sel.Name
	case *ast.CallExpr:
		return written(v.Fun) + "(...)"
	case *ast.FuncLit:
		return "func literal"
	case *ast.ParenExpr:
		return written(v.X)
	case *ast.IndexExpr:
		return written(v.X)
	}
	return "?"
}
