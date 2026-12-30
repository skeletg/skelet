package signalsgrpc

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	"github.com/skeletg/skelet/apps/backend/signals/internal/campaign"
	"github.com/skeletg/skelet/apps/backend/signals/internal/emailtemplate"
	"github.com/skeletg/skelet/apps/backend/signals/internal/flow"
)

// A handler answers a gRPC status or nothing. The net under every method would still turn a bare error into one - but by then the handler has given up saying which: a domain's finer code
// (ALREADY_EXISTS, FAILED_PRECONDITION) is only its mapper's to give, and a return that skips the mapper is how "segment not found" once travelled as UNKNOWN.
//
// So this reads the package's source and holds every method a service registers to one rule. A function is status-clean when every error it returns is
//   - nil,
//   - status.Error or status.Errorf,
//   - a call to a status-clean function of this package - grpcErr, a domain's mapper, a gate, a parse helper - or
//   - a variable whose last write before the return was one of those.
//
// A call into another package is never status-clean, whatever it happens to return today: its error goes through grpcErr or the domain's mapper. The scan reads no types, so "last write" is the
// nearest one above the return that is still in scope; a write inside a function literal counts against the variable.
// A function the rule cannot read but which does answer a status says so above its declaration: //grpc:status <why>
func TestEveryHandlerAnswersAStatus(t *testing.T) {
	s, err := scanDir(".")
	if err != nil {
		t.Fatal(err)
	}
	read := map[string]bool{} // "Service/Method" of every handler the scan found
	for _, fi := range s.fns {
		if fi.handler {
			read[fi.service+"/"+fi.decl.Name.Name] = true
		}
	}

	// What the server registers is what must be held to the rule - a method the scan did not find is one it did not check
	srv := NewServer(Deps{
		ServiceKeys: testKeys, Channels: analytics.NewChannelRoster(nil),
		Flows: &flow.Service{}, Campaigns: &campaign.Service{}, Builder: &emailtemplate.Service{},
	})
	t.Cleanup(srv.Stop)
	registered := 0
	for name, info := range srv.GetServiceInfo() {
		if !strings.HasPrefix(name, "skelet.signals.") {
			continue // health and reflection are grpc's own
		}
		service := name[strings.LastIndex(name, ".")+1:]
		for _, m := range info.Methods {
			registered++
			if !read[service+"/"+m.Name] {
				t.Errorf("%s/%s is registered and the scan found no handler for it - it reads a method of a type that embeds signalsv1.Unimplemented%sServer", service, m.Name, service)
			}
		}
	}
	if registered < 100 || len(read) < registered {
		t.Fatalf("the server registers %d methods and the scan read %d handlers - a gate that reads nothing passes", registered, len(read))
	}

	for _, d := range s.findings() {
		t.Errorf("%s:%d: %s returns an error that may not be a gRPC status: %s - answer it through grpcErr or the domain's mapper",
			filepath.Base(d.pos.Filename), d.pos.Line, d.fn, d.what)
	}
}

// The scan on a package small enough to read: it names the handler that returns a domain error bare, follows a helper to the return at fault, and leaves alone what is mapped
func TestTheStatusScanFindsABareReturnAndNothingElse(t *testing.T) {
	const src = `package x

type server struct {
	pb.UnimplementedThingServiceServer
	svc domain
}

func (s *server) Bare(ctx context.Context, in *pb.In) (*pb.Out, error) {
	out, err := s.svc.Get(ctx)
	if err != nil {
		return nil, err // want
	}
	return out, nil
}

func (s *server) Mapped(ctx context.Context, in *pb.In) (*pb.Out, error) {
	out, err := s.svc.Get(ctx)
	if err != nil {
		return nil, grpcErr(ctx, err)
	}
	return out, nil
}

func (s *server) Gated(ctx context.Context, in *pb.In) (*pb.Out, error) {
	if err := requireSystem(ctx); err != nil {
		return nil, err
	}
	id, err := parseID(in.Id)
	if err != nil {
		return nil, err
	}
	if id == "" {
		return nil, status.Error(codes.NotFound, "no such thing")
	}
	return &pb.Out{}, nil
}

func (s *server) ThroughAHelper(ctx context.Context, in *pb.In) (*pb.Out, error) {
	out, err := s.load(ctx)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *server) load(ctx context.Context) (*pb.Out, error) {
	return s.svc.Get(ctx) // want
}

func (s *server) Rewritten(ctx context.Context, in *pb.In) (*pb.Out, error) {
	id, err := parseID(in.Id)
	if err != nil {
		return nil, err
	}
	_, err = s.svc.Find(ctx, id)
	return nil, err // want
}

func (s *server) Shadowed(ctx context.Context, in *pb.In) (*pb.Out, error) {
	if _, err := s.svc.Get(ctx); err != nil {
		return nil, grpcErr(ctx, err)
	}
	err := requireSystem(ctx)
	return nil, err
}

func (s *server) Wrapped(ctx context.Context, in *pb.In) (*pb.Out, error) {
	if err := s.svc.Sweep(ctx); err != nil {
		return nil, fmt.Errorf("sweep: %w", err) // want
	}
	return &pb.Out{}, nil
}

func (s *server) Watch(in *pb.In, stream pb.Thing_WatchServer) error {
	return stream.Send(&pb.Out{}) // want
}

func (s *server) InALiteral(ctx context.Context, in *pb.In) (*pb.Out, error) {
	var err error
	s.svc.Each(func() { err = s.svc.Sweep(ctx) })
	return nil, err // want
}

func requireSystem(ctx context.Context) error { return status.Error(codes.PermissionDenied, "system only") }

func parseID(raw string) (string, error) {
	if raw == "" {
		return "", status.Errorf(codes.InvalidArgument, "an id is required")
	}
	return raw, nil
}

//grpc:status hands back what it was given only when that already is a status
func grpcErr(ctx context.Context, err error) error { return err }

func neverAnswered() error { return errors.New("nobody returns this to a caller") }
`
	s, err := scanSources(map[string][]byte{"thing.go": []byte(src)})
	if err != nil {
		t.Fatal(err)
	}
	want := map[int]bool{} // the lines the fixture marks
	for i, line := range strings.Split(src, "\n") {
		if strings.HasSuffix(line, "// want") {
			want[i+1] = true
		}
	}
	got := map[int]string{}
	for _, d := range s.findings() {
		got[d.pos.Line] = d.fn
	}
	for line := range want {
		if got[line] == "" {
			t.Errorf("line %d returns an error that is not a status, and the scan passed it", line)
		}
	}
	for line, fn := range got {
		if !want[line] {
			t.Errorf("%s (line %d) is reported and answers a status", fn, line)
		}
	}
	if len(want) != 6 {
		t.Fatalf("the fixture marks %d lines, want 6", len(want))
	}
	if got[lineOf(src, "return s.svc.Get(ctx) // want")] != "server.load" {
		t.Errorf("a handler that answers through a helper should be reported at the helper's return, got %v", got)
	}
	handlers := 0
	for _, fi := range s.fns {
		if fi.handler {
			handlers++
			if fi.service != "ThingService" {
				t.Errorf("%s serves %q, want ThingService", fi.key, fi.service)
			}
		}
	}
	if handlers != 9 {
		t.Errorf("read %d handlers, want the 9 exported methods of the server", handlers)
	}
}

func lineOf(src, text string) int {
	for i, line := range strings.Split(src, "\n") {
		if strings.Contains(line, text) {
			return i + 1
		}
	}
	return 0
}

// statusDirective marks a function as answering a status by a rule the scan cannot read off its returns - it says why
const statusDirective = "//grpc:status "

type fnInfo struct {
	key     string // "name" or "recvType.name"
	decl    *ast.FuncDecl
	file    string
	recv    string // receiver variable name, "" for a function
	recvTyp string
	errLast bool   // its last result is error
	handler bool   // an exported method of a type that embeds an Unimplemented*Server
	service string // for a handler, the service its type serves
	said    string // the directive's reason
}

type dirty struct {
	pos  token.Position
	fn   string
	what string
	via  string // the package function whose own returns are the problem, "" when the return itself is
}

type scan struct {
	fset  *token.FileSet
	fns   map[string]*fnInfo
	clean map[string]bool
}

// scanDir reads the package's own files, tests left out
func scanDir(dir string) (*scan, error) {
	names, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return nil, err
	}
	srcs := map[string][]byte{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		srcs[name] = raw
	}
	return scanSources(srcs)
}

func scanSources(srcs map[string][]byte) (*scan, error) {
	s := &scan{fset: token.NewFileSet(), fns: map[string]*fnInfo{}, clean: map[string]bool{}}
	servers := map[string]string{} // type name -> the service it serves
	var files []*ast.File
	for name, raw := range srcs {
		f, err := parser.ParseFile(s.fset, name, raw, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
		ast.Inspect(f, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, fld := range st.Fields.List {
				if len(fld.Names) != 0 {
					continue
				}
				if sel, ok := fld.Type.(*ast.SelectorExpr); ok && strings.HasPrefix(sel.Sel.Name, "Unimplemented") && strings.HasSuffix(sel.Sel.Name, "Server") {
					servers[ts.Name.Name] = strings.TrimSuffix(strings.TrimPrefix(sel.Sel.Name, "Unimplemented"), "Server")
				}
			}
			return true
		})
	}
	for _, f := range files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			fi := &fnInfo{key: fd.Name.Name, decl: fd, file: filepath.Base(s.fset.Position(fd.Pos()).Filename)}
			if fd.Recv != nil && len(fd.Recv.List) == 1 {
				t := fd.Recv.List[0].Type
				if star, ok := t.(*ast.StarExpr); ok {
					t = star.X
				}
				if id, ok := t.(*ast.Ident); ok {
					fi.recvTyp = id.Name
					fi.key = id.Name + "." + fd.Name.Name
				}
				if len(fd.Recv.List[0].Names) == 1 {
					fi.recv = fd.Recv.List[0].Names[0].Name
				}
			}
			if res := fd.Type.Results; res != nil && len(res.List) > 0 {
				if id, ok := res.List[len(res.List)-1].Type.(*ast.Ident); ok && id.Name == "error" {
					fi.errLast = true
				}
			}
			if svc, ok := servers[fi.recvTyp]; ok && fd.Name.IsExported() {
				fi.handler, fi.service = true, svc
			}
			if fd.Doc != nil {
				for _, c := range fd.Doc.List {
					if why, ok := strings.CutPrefix(c.Text, statusDirective); ok {
						fi.said = strings.TrimSpace(why)
					}
				}
			}
			s.fns[fi.key] = fi
		}
	}
	for k, fi := range s.fns {
		s.clean[k] = fi.errLast
	}
	for changed := true; changed; {
		changed = false
		for k, fi := range s.fns {
			if !s.clean[k] || fi.said != "" {
				continue
			}
			if len(s.dirtyReturns(fi)) > 0 {
				s.clean[k] = false
				changed = true
			}
		}
	}
	return s, nil
}

// event is one write to a variable: where, in which scope it was declared when it is a :=, and whether what was written is a status
type event struct {
	pos    token.Pos
	scope  ast.Node // set for a := - the write is invisible once this has ended
	why    string   // "" when clean
	callee string
}

func (s *scan) dirtyReturns(fi *fnInfo) []dirty {
	var out []dirty
	events := map[string][]event{}
	var stack []ast.Node
	scopeOf := func() ast.Node {
		for _, n := range slices.Backward(stack) {
			switch n.(type) {
			case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.CaseClause, *ast.CommClause, *ast.FuncLit:
				return n
			}
		}
		return fi.decl.Body
	}
	inLit := func() bool {
		for _, n := range stack {
			if _, ok := n.(*ast.FuncLit); ok {
				return true
			}
		}
		return false
	}
	var returns []*ast.ReturnStmt
	ast.Inspect(fi.decl.Body, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		switch x := n.(type) {
		case *ast.AssignStmt:
			define := x.Tok == token.DEFINE
			for i, lhs := range x.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || id.Name == "_" {
					continue
				}
				ev := event{pos: x.Pos()}
				if define {
					ev.scope = scopeOf()
				}
				switch {
				case inLit() && !define:
					ev.why = "written inside a function literal"
				case len(x.Rhs) == 1 && len(x.Lhs) > 1:
					if i == len(x.Lhs)-1 {
						ev.why, ev.callee = s.exprDirty(fi, x.Rhs[0], x.Pos(), events)
					} else {
						ev.why = "not the error a call returned"
					}
				case len(x.Rhs) == len(x.Lhs):
					ev.why, ev.callee = s.exprDirty(fi, x.Rhs[i], x.Pos(), events)
				default:
					ev.why = "assigned in a way the scan does not read"
				}
				events[id.Name] = append(events[id.Name], ev)
			}
		case *ast.ValueSpec:
			for i, id := range x.Names {
				ev := event{pos: x.Pos(), scope: scopeOf()}
				if len(x.Values) == len(x.Names) {
					ev.why, ev.callee = s.exprDirty(fi, x.Values[i], x.Pos(), events)
				} else if len(x.Values) != 0 {
					ev.why = "assigned in a way the scan does not read"
				}
				events[id.Name] = append(events[id.Name], ev)
			}
		case *ast.RangeStmt:
			for _, e := range []ast.Expr{x.Key, x.Value} {
				if id, ok := e.(*ast.Ident); ok && id.Name != "_" {
					events[id.Name] = append(events[id.Name], event{pos: x.Pos(), scope: x, why: "a range variable"})
				}
			}
		case *ast.ReturnStmt:
			if !inLit() {
				returns = append(returns, x)
			}
		}
		stack = append(stack, n)
		return true
	})
	if !fi.errLast {
		return nil
	}
	for _, r := range returns {
		var e ast.Expr
		switch {
		case len(r.Results) == 0:
			continue // a naked return: the named result, which the writes above already answer for
		case len(r.Results) == 1 && fi.decl.Type.Results.NumFields() > 1:
			e = r.Results[0] // return f(...): the call answers for all of it
		default:
			e = r.Results[len(r.Results)-1]
		}
		if why, callee := s.exprDirty(fi, e, r.Pos(), events); why != "" {
			out = append(out, dirty{pos: s.fset.Position(r.Pos()), fn: fi.key, what: why, via: callee})
		}
	}
	return out
}

// exprDirty says why the error an expression holds may not be a gRPC status, or "" when it is one. callee names the package function to look at when the fault is in there
func (s *scan) exprDirty(fi *fnInfo, e ast.Expr, at token.Pos, events map[string][]event) (string, string) {
	switch x := e.(type) {
	case *ast.Ident:
		if x.Name == "nil" {
			return "", ""
		}
		var last *event
		for i := range events[x.Name] {
			ev := &events[x.Name][i]
			if ev.pos >= at {
				continue
			}
			if ev.scope != nil && !(ev.scope.Pos() <= at && at <= ev.scope.End()) {
				continue
			}
			if last == nil || ev.pos > last.pos {
				last = ev
			}
		}
		if last == nil {
			if fi.decl.Type.Results != nil {
				for _, f := range fi.decl.Type.Results.List {
					for _, n := range f.Names {
						if n.Name == x.Name {
							return "", "" // a named result nothing has written yet
						}
					}
				}
			}
			return x.Name + " is not something this function made: a parameter, or a value from outside", ""
		}
		if last.why == "" {
			return "", ""
		}
		return x.Name + " - " + last.why, last.callee
	case *ast.CallExpr:
		switch f := x.Fun.(type) {
		case *ast.Ident:
			if callee, ok := s.fns[f.Name]; ok {
				if s.clean[callee.key] {
					return "", ""
				}
				return "from " + f.Name + ", which does not always answer a status", callee.key
			}
			return "from " + f.Name + ", which is not a function of this package", ""
		case *ast.SelectorExpr:
			if pkg, ok := f.X.(*ast.Ident); ok {
				if pkg.Name == "status" && (f.Sel.Name == "Error" || f.Sel.Name == "Errorf") {
					return "", ""
				}
				if fi.recv != "" && pkg.Name == fi.recv {
					if callee, ok := s.fns[fi.recvTyp+"."+f.Sel.Name]; ok {
						if s.clean[callee.key] {
							return "", ""
						}
						return "from " + callee.key + ", which does not always answer a status", callee.key
					}
				}
			}
			if inner, ok := f.X.(*ast.CallExpr); ok && f.Sel.Name == "Err" && len(x.Args) == 0 {
				if sel, ok := inner.Fun.(*ast.SelectorExpr); ok {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "status" {
						return "", "" // status.New(...).Err(), status.FromContextError(...).Err()
					}
				}
			}
			return "from " + exprText(f) + ", a call outside this package", ""
		}
		return "from a call the scan cannot name", ""
	}
	return "an expression the scan cannot read as a status", ""
}

func exprText(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.SelectorExpr:
		return exprText(x.X) + "." + x.Sel.Name
	case *ast.CallExpr:
		return exprText(x.Fun) + "()"
	}
	return "..."
}

// findings are the returns that keep a handler from being status-clean: its own, and those of the package functions it answers through
func (s *scan) findings() []dirty {
	seen := map[string]bool{}
	var out []dirty
	var visit func(key string)
	visit = func(key string) {
		if seen[key] {
			return
		}
		seen[key] = true
		fi := s.fns[key]
		if fi == nil || s.clean[key] {
			return
		}
		for _, d := range s.dirtyReturns(fi) {
			if d.via != "" {
				visit(d.via)
				continue
			}
			out = append(out, d)
		}
	}
	for k, fi := range s.fns {
		if fi.handler {
			visit(k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].pos.Filename != out[j].pos.Filename {
			return out[i].pos.Filename < out[j].pos.Filename
		}
		return out[i].pos.Line < out[j].pos.Line
	})
	return out
}
