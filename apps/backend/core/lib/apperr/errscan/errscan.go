// Package errscan reads Go source for the errors it builds: the ones made in a function body with no class, the package-level sentinels, the apperr.RegisterSentinel calls and every code a tree can answer with
// It is what the gates in lib/apperr and in the Signals module are written on, and what the docs generator lists codes from. Standard library only, and it parses without type-checking, so it runs in a test in well under a second
package errscan

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// DirectivePrefix opens the line comment that lets one site through: //apperr:unclassified <why this error never reaches a caller>
// It goes at the end of the line that builds the error, or alone on the line above it. A directive that matches nothing is itself a finding
const DirectivePrefix = "//apperr:unclassified"

// The import path every apperr call is recognised by, whatever name a file imports it under
const apperrSuffix = "/lib/apperr"

type Pos struct {
	File string // slash-separated, under the root as it was given to Scan
	Line int
}

func (p Pos) String() string { return p.File + ":" + strconv.Itoa(p.Line) }

// Site is an error built inside a function with nothing that says what class it is: errors.New, or fmt.Errorf whose format does not wrap with %w
type Site struct {
	Pos
	Dir    string // the package directory
	Func   string // the enclosing function or method, "" in a function literal at package level
	Call   string // "errors.New" or "fmt.Errorf"
	Reason string // what its directive says, "" when it has none
}

// Sentinel is a package-level variable holding an error built in place
type Sentinel struct {
	Pos
	Dir    string
	Name   string
	Call   string // "errors.New" and "fmt.Errorf" need a registration; "apperr.New" and the other constructors carry their own code and class
	Reason string // what its directive says, "" when it has none
}

// Classified reports whether the sentinel states its own code and class, so the registry has nothing to add
func (s Sentinel) Classified() bool { return strings.HasPrefix(s.Call, "apperr.") }

type Registration struct {
	Pos
	Dir   string
	Pkg   string // the qualifier when the sentinel is another package's, "" for one of the package's own
	Name  string
	Code  string // "" when the argument is not a string literal
	Class string // the apperr.Class* identifier, "" when the argument is not one
}

// Code is one place a code is tied to a class: a registration, apperr.New, an apperr.Error literal with a Code, or one of the short constructors
type Code struct {
	Pos
	Dir   string
	Code  string // "" when the code is not a string literal
	Class string // the apperr.Class* identifier, "" when it is not one
	Via   string // "RegisterSentinel", "New", "Error{}", "Invalid", ...
}

type Directive struct {
	Pos
	Reason string
	Used   bool // a Site or a Sentinel sits on its line, or on the line below when the directive has its line to itself
	alone  bool
}

type Tree struct {
	Dirs          []string // every package directory that had a file to read
	Sites         []Site
	Sentinels     []Sentinel
	Registrations []Registration
	Codes         []Code
	Directives    []Directive
}

// The code and class each short constructor answers with - kept beside the scanner so a list of codes needs no second source
var constructors = map[string][2]string{
	"Invalid":      {"INVALID_INPUT", "ClassValidation"},
	"Invalidf":     {"INVALID_INPUT", "ClassValidation"},
	"InvalidField": {"INVALID_INPUT", "ClassValidation"},
	"NotFound":     {"NOT_FOUND", "ClassNotFound"},
	"NotFoundf":    {"NOT_FOUND", "ClassNotFound"},
	"Conflict":     {"CONFLICT", "ClassConflict"},
	"Conflictf":    {"CONFLICT", "ClassConflict"},
	"Unavailable":  {"NOT_CONFIGURED", "ClassUnavailable"},
	"Unavailablef": {"NOT_CONFIGURED", "ClassUnavailable"},
	"Internal":     {"INTERNAL", "ClassInternal"},
	"Internalf":    {"INTERNAL", "ClassInternal"},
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
				return fmt.Errorf("errscan: %w", err)
			}
			t.readFile(fset, filepath.ToSlash(p), f, src)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	t.Dirs = dedupe(t.Dirs)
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
	t       *Tree
	fset    *token.FileSet
	file    string
	dir     string
	imports map[string]string // the name a file uses for a package -> its import path
	first   int               // index of this file's first directive in t.Directives
}

func (t *Tree) readFile(fset *token.FileSet, file string, f *ast.File, src []byte) {
	s := &fileScan{t: t, fset: fset, file: file, dir: path.Dir(file), imports: map[string]string{}, first: len(t.Directives)}
	t.Dirs = append(t.Dirs, s.dir)
	for _, imp := range f.Imports {
		p, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		name := path.Base(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		s.imports[name] = p
	}
	for _, group := range f.Comments {
		for _, c := range group.List {
			if rest, ok := strings.CutPrefix(c.Text, DirectivePrefix); ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
				at := fset.Position(c.Pos())
				before := src[at.Offset-(at.Column-1) : at.Offset]
				t.Directives = append(t.Directives, Directive{Pos: s.pos(c.Pos()), Reason: strings.TrimSpace(rest), alone: strings.TrimSpace(string(before)) == ""})
			}
		}
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body == nil {
				continue
			}
			packageInit := d.Recv == nil && (d.Name.Name == "init" || d.Name.Name == "main")
			s.walk(d.Body, d.Name.Name, !packageInit)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				for i, value := range vs.Values {
					if d.Tok == token.VAR && i < len(vs.Names) {
						if call, ok := value.(*ast.CallExpr); ok {
							if built := s.built(call); built != "" {
								s.sentinel(vs.Names[i].Name, built, call)
							}
						}
					}
					s.walk(value, "", false) // at package level only a function literal opens a body; the codes a sentinel names are read either way
				}
			}
		}
	}
}

// walk records what a subtree builds. inFunc is false at package level, where only a function literal opens a body
func (s *fileScan) walk(root ast.Node, fn string, inFunc bool) {
	ast.Inspect(root, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			if !inFunc {
				s.walk(x.Body, fn, true)
				return false
			}
		case *ast.CallExpr:
			s.codes(x)
			if inFunc {
				if call := s.unclassified(x); call != "" {
					pos := s.pos(x.Pos())
					s.t.Sites = append(s.t.Sites, Site{Pos: pos, Dir: s.dir, Func: fn, Call: call, Reason: s.claim(pos.Line)})
				}
			}
		case *ast.CompositeLit:
			s.literal(x)
		}
		return true
	})
}

// "errors.New" or "fmt.Errorf" when the call builds an error with no class, "" otherwise. A format that is not a string literal cannot be shown to wrap, so it counts
func (s *fileScan) unclassified(call *ast.CallExpr) string {
	switch {
	case s.isCall(call, "errors", "New"):
		return "errors.New"
	case s.isCall(call, "fmt", "Errorf"):
		if len(call.Args) > 0 {
			if lit, ok := call.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if format, err := strconv.Unquote(lit.Value); err == nil && strings.Contains(format, "%w") {
					return ""
				}
			}
		}
		return "fmt.Errorf"
	}
	return ""
}

// How a package-level value was built, when it is an error built in place: "errors.New", "fmt.Errorf", or "apperr.<constructor>"
func (s *fileScan) built(call *ast.CallExpr) string {
	if s.isCall(call, "errors", "New") {
		return "errors.New"
	}
	if s.isCall(call, "fmt", "Errorf") {
		return "fmt.Errorf"
	}
	if name, ok := s.apperrCall(call); ok {
		if _, short := constructors[name]; short || name == "New" {
			return "apperr." + name
		}
	}
	// apperr.New(...).With(...) and the like: the receiver is what built it
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		if inner, ok := sel.X.(*ast.CallExpr); ok {
			return s.built(inner)
		}
	}
	return ""
}

func (s *fileScan) sentinel(name, built string, call *ast.CallExpr) {
	pos := s.pos(call.Pos())
	sen := Sentinel{Pos: pos, Dir: s.dir, Name: name, Call: built}
	if !sen.Classified() {
		sen.Reason = s.claim(pos.Line)
	}
	s.t.Sentinels = append(s.t.Sentinels, sen)
}

// codes records the code and class a call ties together, walking into a receiver chain so apperr.New(...).Because(err) is still read
func (s *fileScan) codes(call *ast.CallExpr) {
	name, ok := s.apperrCall(call)
	if !ok {
		return
	}
	pos := s.pos(call.Pos())
	switch {
	case name == "RegisterSentinel" && len(call.Args) == 3:
		reg := Registration{Pos: pos, Dir: s.dir, Code: stringLit(call.Args[1]), Class: s.class(call.Args[2])}
		switch a := call.Args[0].(type) {
		case *ast.Ident:
			reg.Name = a.Name
		case *ast.SelectorExpr:
			reg.Name = a.Sel.Name
			if q, ok := a.X.(*ast.Ident); ok {
				reg.Pkg = q.Name
			}
		}
		s.t.Registrations = append(s.t.Registrations, reg)
		s.t.Codes = append(s.t.Codes, Code{Pos: pos, Dir: s.dir, Code: reg.Code, Class: reg.Class, Via: name})
	case name == "New" && len(call.Args) == 3:
		s.t.Codes = append(s.t.Codes, Code{Pos: pos, Dir: s.dir, Code: stringLit(call.Args[0]), Class: s.class(call.Args[1]), Via: name})
	default:
		if c, short := constructors[name]; short {
			s.t.Codes = append(s.t.Codes, Code{Pos: pos, Dir: s.dir, Code: c[0], Class: c[1], Via: name})
		}
	}
}

// An apperr.Error literal that names a code - one with no Code key is a wrapper, and resolves through what it wraps
func (s *fileScan) literal(lit *ast.CompositeLit) {
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Error" || !s.isApperr(sel.X) {
		return
	}
	var code, class ast.Expr
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		switch key, _ := kv.Key.(*ast.Ident); {
		case key == nil:
		case key.Name == "Code":
			code = kv.Value
		case key.Name == "Class":
			class = kv.Value
		}
	}
	if code == nil {
		return
	}
	c := Code{Pos: s.pos(lit.Pos()), Dir: s.dir, Code: stringLit(code), Via: "Error{}"}
	if class != nil {
		c.Class = s.class(class)
	}
	s.t.Codes = append(s.t.Codes, c)
}

// claim returns the reason of the directive at the end of this line, or alone on the line above, and marks it used - one trailing the line above belongs to that line's own error
func (s *fileScan) claim(line int) string {
	for i := s.first; i < len(s.t.Directives); i++ {
		d := &s.t.Directives[i]
		if d.Line == line || (d.Line == line-1 && d.alone) {
			d.Used = true
			return d.Reason
		}
	}
	return ""
}

func (s *fileScan) pos(p token.Pos) Pos {
	return Pos{File: s.file, Line: s.fset.Position(p).Line}
}

// isCall matches pkg.name by the package's import path, so an alias or a look-alike package of the same name does not fool it
func (s *fileScan) isCall(call *ast.CallExpr, pkgPath, name string) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != name {
		return false
	}
	q, ok := sel.X.(*ast.Ident)
	return ok && s.imports[q.Name] == pkgPath
}

func (s *fileScan) isApperr(x ast.Expr) bool {
	q, ok := x.(*ast.Ident)
	return ok && strings.HasSuffix(s.imports[q.Name], apperrSuffix)
}

func (s *fileScan) apperrCall(call *ast.CallExpr) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !s.isApperr(sel.X) {
		return "", false
	}
	return sel.Sel.Name, true
}

func (s *fileScan) class(x ast.Expr) string {
	sel, ok := x.(*ast.SelectorExpr)
	if !ok || !s.isApperr(sel.X) || !strings.HasPrefix(sel.Sel.Name, "Class") {
		return ""
	}
	return sel.Sel.Name
}

func stringLit(x ast.Expr) string {
	lit, ok := x.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	v, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return v
}

func dedupe(in []string) []string {
	sort.Strings(in)
	out := in[:0]
	for i, v := range in {
		if i == 0 || v != in[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// Unclassified is every Site no directive speaks for
func (t *Tree) Unclassified() []Site {
	var out []Site
	for _, s := range t.Sites {
		if s.Reason == "" {
			out = append(out, s)
		}
	}
	return out
}

// Stale is every directive that sits on nothing, or gives no reason
func (t *Tree) Stale() []Directive {
	var out []Directive
	for _, d := range t.Directives {
		if !d.Used || d.Reason == "" {
			out = append(out, d)
		}
	}
	return out
}

// Clashes lists every code the tree ties to more than one class, as "CODE: ClassA at file:line, ClassB at file:line"
func (t *Tree) Clashes() []string {
	first := map[string]Code{}
	seen := map[string]bool{}
	var out []string
	for _, c := range t.Codes {
		if c.Code == "" || c.Class == "" {
			continue
		}
		f, ok := first[c.Code]
		if !ok {
			first[c.Code] = c
			continue
		}
		if f.Class != c.Class && !seen[c.Code+c.Class] {
			seen[c.Code+c.Class] = true
			out = append(out, fmt.Sprintf("%s: %s at %s, %s at %s", c.Code, f.Class, f.Pos, c.Class, c.Pos))
		}
	}
	sort.Strings(out)
	return out
}
