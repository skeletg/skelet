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

// CodesPrefix opens the line comment a call whose code is computed declares its codes with, so the list of codes a tree can answer with stays whole:
//
//	//apperr:codes CHECKOUT_EMAIL_REQUIRED CHECKOUT_PHONE_REQUIRED   the codes this call answers with
//	//apperr:codes * a plugin names its own                          a set nobody can list, and why
//
// It is placed like the other directive, and like it is a finding when it sits on no such call
const CodesPrefix = "//apperr:codes"

// The import path every apperr call is recognised by, whatever name a file imports it under
const apperrSuffix = "/lib/apperr"

// The import path of the HTTP error writer, whose Refuse(w, r, status, code, class, msg) answers with the code and class it is handed: the call is where they are read
const httpxSuffix = "/lib/httpx"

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
	Dir     string
	Name    string
	Call    string // "errors.New" and "fmt.Errorf" need a registration; "apperr.New" and the other constructors carry their own code and class
	Reason  string // what its directive says, "" when it has none
	Message string // the text it was built with, "" when that is not written in place
}

// Classified reports whether the sentinel states its own code and class, so the registry has nothing to add
func (s Sentinel) Classified() bool { return strings.HasPrefix(s.Call, "apperr.") }

type Registration struct {
	Pos
	Dir     string
	Pkg     string // the qualifier when the sentinel is another package's, "" for one of the package's own
	PkgPath string // the import path that qualifier names in the file, "" for one of the package's own
	Name    string
	Code    string // "" when the argument is not a string literal
	Class   string // the apperr.Class* identifier, "" when the argument is not one
}

// Code is one place a code is tied to a class: a registration, apperr.New, an apperr.Error literal with a Code, or one of the short constructors
// A Leak is an error's own text on its way into a refusal's message: a constructor of a class both surfaces answer verbatim, with an error value among its arguments. Only apperr.Quote lets one through - which makes each a decision somebody took, for a parse error of what the caller sent - and anything else belongs in Because.
// Read without types, so an error value is told by how it is written: err, a name ending in err or Err, an exported Err* sentinel, or a call to .Error()
type Leak struct {
	Pos
	Dir  string
	Call string // "Invalidf", "New", "WrapClass", ...
	Arg  string // "err", "perr", "cause.Error()"
}

type Code struct {
	Pos
	Dir     string
	Code    string // "" when the code is not a string literal
	Class   string // the apperr.Class* identifier, "" when it is not one
	Via     string // "RegisterSentinel", "New", "Error{}", "Invalid", ...
	Message string // the sentence it is built with, when that is written in place: a string literal, or the format handed to an ...f constructor or to fmt.Sprintf. "" when it is computed, and for a registration, whose text is its sentinel's
	Dynamic bool   // the code or the class is computed, and an //apperr:codes directive on the call says what it can be - "" for a set the directive calls open
}

type Directive struct {
	Pos
	Reason string
	Used   bool     // what it speaks for sits on its line, or on the line below when the directive has its line to itself
	Codes  []string // an //apperr:codes directive's list, nil for an open one and for //apperr:unclassified
	Open   bool     // //apperr:codes * <reason>
	codes  bool     // an //apperr:codes directive
	alone  bool
}

// A Parse is a parser's verdict on a value, handed on with no class: returned as it came, or wrapped with %w. Whether that is a hole depends on whose value it was - the caller's, and the refusal answers INTERNAL; the system's own (a stored row, a provider's reply), and INTERNAL is right - which no scan can tell. So this is a list to read, not a gate
type Parse struct {
	Pos
	Dir      string
	Func     string // the enclosing function or method
	Parser   string // "strconv.ParseInt", "uuid.Parse", "json.Unmarshal", ...
	Bare     bool   // returned as it came, rather than wrapped with %w
	Sentinel bool   // wrapped together with something else (two %w): what it answers as is the other thing's to say
}

type Tree struct {
	Dirs          []string // every package directory that had a file to read
	Sites         []Site
	Parses        []Parse
	Leaks         []Leak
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

// What reads a value somebody typed or sent, by import path. A Decode on a json.Decoder is matched apart, by where the decoder came from
var parsers = map[string][]string{
	"strconv":                {"Atoi", "ParseInt", "ParseUint", "ParseFloat", "ParseBool", "Unquote"},
	"github.com/google/uuid": {"Parse", "ParseBytes"},
	"encoding/json":          {"Unmarshal"},
	"time":                   {"Parse", "ParseInLocation", "ParseDuration", "LoadLocation"},
	"net/url":                {"Parse", "ParseRequestURI", "ParseQuery"},
	"net/mail":               {"ParseAddress"},
	"net/netip":              {"ParseAddr", "ParsePrefix", "ParseAddrPort"},
	"net":                    {"ParseCIDR", "SplitHostPort"},
	"regexp":                 {"Compile"},
	"encoding/hex":           {"DecodeString"},
}

type fileScan struct {
	t       *Tree
	fset    *token.FileSet
	file    string
	dir     string
	imports map[string]string // the name a file uses for a package -> its import path
	first   int               // index of this file's first directive in t.Directives
	own     bool              // the file is one of the apperr package's own, where New and the classes are written with no qualifier
}

func (t *Tree) readFile(fset *token.FileSet, file string, f *ast.File, src []byte) {
	s := &fileScan{t: t, fset: fset, file: file, dir: path.Dir(file), imports: map[string]string{}, first: len(t.Directives)}
	s.own = strings.HasSuffix("/"+s.dir, apperrSuffix)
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
			rest, ok := strings.CutPrefix(c.Text, DirectivePrefix)
			codes := false
			if !ok {
				rest, ok = strings.CutPrefix(c.Text, CodesPrefix)
				codes = true
			}
			if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
				continue
			}
			at := fset.Position(c.Pos())
			before := src[at.Offset-(at.Column-1) : at.Offset]
			d := Directive{Pos: s.pos(c.Pos()), Reason: strings.TrimSpace(rest), codes: codes, alone: strings.TrimSpace(string(before)) == ""}
			if codes {
				d.Reason, d.Codes, d.Open = readCodes(d.Reason)
			}
			t.Directives = append(t.Directives, d)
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
			s.parses(d.Body, d.Name.Name)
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
			s.leaks(x)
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
	sen := Sentinel{Pos: pos, Dir: s.dir, Name: name, Call: built, Message: s.builtWith(call)}
	if !sen.Classified() {
		sen.Reason = s.claim(pos.Line)
	}
	s.t.Sentinels = append(s.t.Sentinels, sen)
}

// The text a package-level error was built with: the first argument of errors.New and fmt.Errorf, the message of an apperr constructor
func (s *fileScan) builtWith(call *ast.CallExpr) string {
	if s.isCall(call, "errors", "New") || s.isCall(call, "fmt", "Errorf") {
		return sentence(call.Args, 0)
	}
	if name, ok := s.apperrCall(call); ok {
		return sentence(call.Args, messageArg(name))
	}
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		if inner, ok := sel.X.(*ast.CallExpr); ok {
			return s.builtWith(inner)
		}
	}
	return ""
}

// Which argument of an apperr constructor is the message
func messageArg(name string) int {
	switch name {
	case "New":
		return 2
	case "InvalidField":
		return 1
	}
	return 0
}

// sentence reads the message at args[i] as far as it is written in place: a string literal, the format of a fmt.Sprintf, or the literal a concatenation opens with, followed by "..."
func sentence(args []ast.Expr, i int) string {
	if i >= len(args) {
		return ""
	}
	switch x := args[i].(type) {
	case *ast.BasicLit:
		return stringLit(x)
	case *ast.CallExpr:
		if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Sprintf" && len(x.Args) > 0 {
			return stringLit(x.Args[0])
		}
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			left := x.X
			for {
				inner, ok := left.(*ast.BinaryExpr)
				if !ok || inner.Op != token.ADD {
					break
				}
				left = inner.X
			}
			if lead := stringLit(left); lead != "" {
				return lead + "..."
			}
		}
	}
	return ""
}

// codes records the code and class a call ties together, walking into a receiver chain so apperr.New(...).Because(err) is still read
func (s *fileScan) codes(call *ast.CallExpr) {
	if s.isRefuse(call) {
		s.code(Code{Pos: s.pos(call.Pos()), Dir: s.dir, Code: stringLit(call.Args[3]), Class: s.class(call.Args[4]), Via: "httpx.Refuse", Message: sentence(call.Args, 5)})
		return
	}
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
				reg.PkgPath = s.imports[q.Name]
			}
		}
		s.t.Registrations = append(s.t.Registrations, reg)
		s.t.Codes = append(s.t.Codes, Code{Pos: pos, Dir: s.dir, Code: reg.Code, Class: reg.Class, Via: name})
	case name == "New" && len(call.Args) == 3:
		s.code(Code{Pos: pos, Dir: s.dir, Code: stringLit(call.Args[0]), Class: s.class(call.Args[1]), Via: name, Message: sentence(call.Args, 2)})
	default:
		if c, short := constructors[name]; short {
			s.t.Codes = append(s.t.Codes, Code{Pos: pos, Dir: s.dir, Code: c[0], Class: c[1], Via: name, Message: sentence(call.Args, messageArg(name))})
		}
	}
}

// An apperr.Error literal that names a code - one with no Code key is a wrapper, and resolves through what it wraps
func (s *fileScan) literal(lit *ast.CompositeLit) {
	sel, ok := lit.Type.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Error" || !s.isApperr(sel.X) {
		return
	}
	var code, class, message ast.Expr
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
		case key.Name == "Message":
			message = kv.Value
		}
	}
	if code == nil {
		return
	}
	c := Code{Pos: s.pos(lit.Pos()), Dir: s.dir, Code: stringLit(code), Via: "Error{}"}
	if message != nil {
		c.Message = sentence([]ast.Expr{message}, 0)
	}
	if class != nil {
		c.Class = s.class(class)
	}
	s.code(c)
}

// code records a code built in place. One whose code or class is computed is looked up in an //apperr:codes directive: a listed set becomes one entry each, an open set one entry with no code, and with no directive the entry stays as it is for NonLiteral to report
func (s *fileScan) code(c Code) {
	if c.Code != "" && c.Class != "" {
		s.t.Codes = append(s.t.Codes, c)
		return
	}
	d := s.claimCodes(c.Line)
	switch {
	case d == nil, !d.Open && len(d.Codes) == 0: // a directive that lists nothing speaks for nothing
		s.t.Codes = append(s.t.Codes, c)
	case d.Open:
		c.Dynamic = true
		s.t.Codes = append(s.t.Codes, c)
	default:
		for _, name := range d.Codes {
			s.t.Codes = append(s.t.Codes, Code{Pos: c.Pos, Dir: c.Dir, Code: name, Class: c.Class, Via: c.Via, Message: c.Message, Dynamic: true})
		}
	}
}

// The classes whose message the storefront never answers: it is replaced there, so what it holds is an operator's to read
func masked(class string) bool { return class == "ClassInternal" || class == "ClassUnavailable" }

// leaks records an error value among the arguments of a refusal's message
func (s *fileScan) leaks(call *ast.CallExpr) {
	name, ok := s.apperrCall(call)
	if !ok {
		return
	}
	args := call.Args
	switch {
	case name == "New" && len(call.Args) == 3:
		if masked(s.class(call.Args[1])) {
			return
		}
		args = call.Args[2:]
	case name == "WrapClass" && len(call.Args) == 3: // the wrapped error's text is the message. A class that is computed cannot be judged here, and the one such call hands the reporter a fault
		if class := s.class(call.Args[1]); class != "" && !masked(class) {
			s.t.Leaks = append(s.t.Leaks, Leak{Pos: s.pos(call.Pos()), Dir: s.dir, Call: name, Arg: written(call.Args[0])})
		}
		return
	default:
		if c, short := constructors[name]; !short || masked(c[1]) {
			return
		}
	}
	for _, arg := range args {
		ast.Inspect(arg, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncLit:
				return false
			case *ast.CallExpr:
				if q, ok := s.apperrCall(x); ok && q == "Quote" {
					return false
				}
				if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Error" && len(x.Args) == 0 {
					s.t.Leaks = append(s.t.Leaks, Leak{Pos: s.pos(call.Pos()), Dir: s.dir, Call: name, Arg: written(x)})
					return false
				}
			case *ast.Ident:
				if errorName(x.Name) {
					s.t.Leaks = append(s.t.Leaks, Leak{Pos: s.pos(call.Pos()), Dir: s.dir, Call: name, Arg: x.Name})
				}
			}
			return true
		})
	}
}

// errorName says whether an identifier is written the way this codebase writes an error value: err, perr, parseErr, ErrNotFound. errMsg and the like are not - a lower-case err prefix names a string as often as an error
func errorName(name string) bool {
	if name == "err" || strings.HasSuffix(name, "Err") || (strings.HasSuffix(name, "err") && name == strings.ToLower(name)) {
		return true
	}
	return len(name) > 3 && strings.HasPrefix(name, "Err") && name[3] >= 'A' && name[3] <= 'Z'
}

// An expression as its author wrote it, as far as a finding needs: a name, a selector, a call
func written(x ast.Expr) string {
	switch e := x.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return written(e.X) + "." + e.Sel.Name
	case *ast.CallExpr:
		return written(e.Fun) + "()"
	}
	return "an expression"
}

// readCodes splits what follows //apperr:codes: a list of codes, or * and the reason the set is open. Anything that is not a code makes the directive say nothing, which Stale reports
func readCodes(rest string) (reason string, codes []string, open bool) {
	if after, ok := strings.CutPrefix(rest, "*"); ok {
		return strings.TrimSpace(after), nil, true
	}
	for f := range strings.FieldsSeq(rest) {
		for i, ch := range f {
			if !(ch >= 'A' && ch <= 'Z') && (i == 0 || (ch != '_' && !(ch >= '0' && ch <= '9'))) {
				return "", nil, false
			}
		}
		codes = append(codes, f)
	}
	return "", codes, false
}

// claim returns the reason of the directive at the end of this line, or alone on the line above, and marks it used - one trailing the line above belongs to that line's own error
func (s *fileScan) claim(line int) string {
	for i := s.first; i < len(s.t.Directives); i++ {
		d := &s.t.Directives[i]
		if !d.codes && (d.Line == line || (d.Line == line-1 && d.alone)) {
			d.Used = true
			return d.Reason
		}
	}
	return ""
}

// claimCodes is claim for an //apperr:codes directive
func (s *fileScan) claimCodes(line int) *Directive {
	for i := s.first; i < len(s.t.Directives); i++ {
		d := &s.t.Directives[i]
		if d.codes && (d.Line == line || (d.Line == line-1 && d.alone)) {
			d.Used = true
			return d
		}
	}
	return nil
}

// parses records where a function hands a parser's error on. Three shapes: `if err := parse(v); err != nil { return ... }`, `x, err := parse(v)` with the check on the next line, and `return parse(v)`
func (s *fileScan) parses(body *ast.BlockStmt, fn string) {
	decoders := map[string]bool{} // names bound to json.NewDecoder(...) in this function
	ast.Inspect(body, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok && len(as.Lhs) == 1 && len(as.Rhs) == 1 {
			if call, ok := as.Rhs[0].(*ast.CallExpr); ok && s.isCall(call, "encoding/json", "NewDecoder") {
				if id, ok := as.Lhs[0].(*ast.Ident); ok {
					decoders[id.Name] = true
				}
			}
		}
		return true
	})
	ast.Inspect(body, func(n ast.Node) bool {
		var list []ast.Stmt
		switch x := n.(type) {
		case *ast.BlockStmt:
			list = x.List
		case *ast.CaseClause:
			list = x.Body
		case *ast.CommClause:
			list = x.Body
		case *ast.ReturnStmt:
			if len(x.Results) == 1 {
				if call, ok := x.Results[0].(*ast.CallExpr); ok {
					if name := s.parser(call, decoders); name != "" {
						s.t.Parses = append(s.t.Parses, Parse{Pos: s.pos(x.Pos()), Dir: s.dir, Func: fn, Parser: name, Bare: true})
					}
				}
			}
		}
		for i, stmt := range list {
			switch x := stmt.(type) {
			case *ast.IfStmt:
				if as, ok := x.Init.(*ast.AssignStmt); ok {
					if name, errName := s.parsed(as, decoders); name != "" {
						s.handedOn(x.Body, errName, name, fn)
					}
				}
			case *ast.AssignStmt:
				name, errName := s.parsed(x, decoders)
				if name == "" || i+1 >= len(list) {
					continue
				}
				if next, ok := list[i+1].(*ast.IfStmt); ok && next.Init == nil && notNil(next.Cond, errName) {
					s.handedOn(next.Body, errName, name, fn)
				}
			}
		}
		return true
	})
}

// The parser an assignment calls and the name its error is bound to, "" when it calls none
func (s *fileScan) parsed(as *ast.AssignStmt, decoders map[string]bool) (parser, errName string) {
	if len(as.Rhs) != 1 || len(as.Lhs) == 0 {
		return "", ""
	}
	call, ok := as.Rhs[0].(*ast.CallExpr)
	if !ok {
		return "", ""
	}
	id, ok := as.Lhs[len(as.Lhs)-1].(*ast.Ident)
	if !ok || id.Name == "_" {
		return "", ""
	}
	return s.parser(call, decoders), id.Name
}

func (s *fileScan) parser(call *ast.CallExpr, decoders map[string]bool) string {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	switch x := sel.X.(type) {
	case *ast.Ident:
		if sel.Sel.Name == "Decode" && decoders[x.Name] {
			return "json.Decode"
		}
		for _, name := range parsers[s.imports[x.Name]] {
			if name == sel.Sel.Name {
				return path.Base(s.imports[x.Name]) + "." + name
			}
		}
	case *ast.CallExpr: // json.NewDecoder(r).Decode(&v)
		if sel.Sel.Name == "Decode" && s.isCall(x, "encoding/json", "NewDecoder") {
			return "json.Decode"
		}
	case *ast.SelectorExpr: // base64.StdEncoding.DecodeString(v)
		if q, ok := x.X.(*ast.Ident); ok && sel.Sel.Name == "DecodeString" && s.imports[q.Name] == "encoding/base64" {
			return "base64.DecodeString"
		}
	}
	return ""
}

// handedOn records each return in a failed parse's branch that passes the error on as it came or behind %w. A function literal is another function, and a nested statement that binds the name again is another error
func (s *fileScan) handedOn(body *ast.BlockStmt, errName, parser, fn string) {
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.IfStmt:
			if as, ok := x.Init.(*ast.AssignStmt); ok && binds(as, errName) {
				return false
			}
		case *ast.ReturnStmt:
			for _, r := range x.Results {
				if isIdent(r, errName) {
					s.t.Parses = append(s.t.Parses, Parse{Pos: s.pos(x.Pos()), Dir: s.dir, Func: fn, Parser: parser, Bare: true})
					continue
				}
				call, ok := r.(*ast.CallExpr)
				if !ok || !s.isCall(call, "fmt", "Errorf") || len(call.Args) < 2 {
					continue
				}
				wraps := strings.Count(stringLit(call.Args[0]), "%w")
				if wraps == 0 {
					continue
				}
				for _, a := range call.Args[1:] {
					if isIdent(a, errName) {
						s.t.Parses = append(s.t.Parses, Parse{Pos: s.pos(x.Pos()), Dir: s.dir, Func: fn, Parser: parser, Sentinel: wraps > 1})
						break
					}
				}
			}
		}
		return true
	})
}

func isIdent(x ast.Expr, name string) bool {
	id, ok := x.(*ast.Ident)
	return ok && id.Name == name
}

func binds(as *ast.AssignStmt, name string) bool {
	for _, l := range as.Lhs {
		if isIdent(l, name) {
			return true
		}
	}
	return false
}

// cond is `name != nil`
func notNil(cond ast.Expr, name string) bool {
	b, ok := cond.(*ast.BinaryExpr)
	return ok && b.Op == token.NEQ && isIdent(b.X, name) && isIdent(b.Y, "nil")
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

func (s *fileScan) isRefuse(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Refuse" || len(call.Args) != 6 {
		return false
	}
	q, ok := sel.X.(*ast.Ident)
	return ok && strings.HasSuffix(s.imports[q.Name], httpxSuffix)
}

func (s *fileScan) apperrCall(call *ast.CallExpr) (string, bool) {
	if id, ok := call.Fun.(*ast.Ident); ok && s.own && id.Name == "New" { // the codes the library builds itself - a timeout, an outage - are read where it builds them
		return "New", true
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || !s.isApperr(sel.X) {
		return "", false
	}
	return sel.Sel.Name, true
}

func (s *fileScan) class(x ast.Expr) string {
	if id, ok := x.(*ast.Ident); ok && s.own && strings.HasPrefix(id.Name, "Class") {
		return id.Name
	}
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

// Stale is every directive that sits on nothing, or says nothing: no reason, or for //apperr:codes neither a list of codes nor * and a reason
func (t *Tree) Stale() []Directive {
	var out []Directive
	for _, d := range t.Directives {
		said := d.Reason != ""
		if d.codes && !d.Open {
			said = len(d.Codes) > 0
		}
		if !d.Used || !said {
			out = append(out, d)
		}
	}
	return out
}

// NonLiteral is every code built with a code or a class that is computed and no //apperr:codes directive to say what it can be - one the list of codes cannot hold, and Clashes cannot check
func (t *Tree) NonLiteral() []Code {
	var out []Code
	for _, c := range t.Codes {
		if (c.Code == "" || c.Class == "") && !c.Dynamic {
			out = append(out, c)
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
