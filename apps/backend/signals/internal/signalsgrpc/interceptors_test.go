package signalsgrpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/signalsapi"
)

// A method of the test's own under the server's real chain: what it does is whatever the test hands it
type probe struct {
	unary  func(ctx context.Context) error
	stream func(ctx context.Context) error
}

const (
	probeDo    = "/test.Probe/Do"
	probeWatch = "/test.Probe/Watch"
)

var probeDesc = grpc.ServiceDesc{
	ServiceName: "test.Probe",
	HandlerType: (*any)(nil),
	Methods: []grpc.MethodDesc{{
		MethodName: "Do",
		Handler: func(srv any, ctx context.Context, dec func(any) error, interceptor grpc.UnaryServerInterceptor) (any, error) {
			in := new(emptypb.Empty)
			if err := dec(in); err != nil {
				return nil, err
			}
			run := func(ctx context.Context, _ any) (any, error) {
				if err := srv.(*probe).unary(ctx); err != nil {
					return nil, err
				}
				return new(emptypb.Empty), nil
			}
			return interceptor(ctx, in, &grpc.UnaryServerInfo{Server: srv, FullMethod: probeDo}, run)
		},
	}},
	Streams: []grpc.StreamDesc{{
		StreamName:    "Watch",
		ServerStreams: true,
		Handler:       func(srv any, ss grpc.ServerStream) error { return srv.(*probe).stream(ss.Context()) },
	}},
}

func probeConn(t *testing.T, p *probe) *grpc.ClientConn {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := grpc.NewServer(serverOptions(Deps{ServiceKeys: testKeys})...)
	srv.RegisterService(&probeDesc, p)
	go func() { _ = srv.Serve(lis) }()
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close(); srv.Stop() })
	return conn
}

func do(ctx context.Context, conn *grpc.ClientConn) error {
	return conn.Invoke(ctx, probeDo, new(emptypb.Empty), new(emptypb.Empty))
}

// A server stream's error arrives on the first read
func watch(ctx context.Context, conn *grpc.ClientConn) error {
	cs, err := conn.NewStream(ctx, &probeDesc.Streams[0], probeWatch)
	if err != nil {
		return err
	}
	if err := cs.SendMsg(new(emptypb.Empty)); err != nil {
		return err
	}
	if err := cs.CloseSend(); err != nil {
		return err
	}
	if err := cs.RecvMsg(new(emptypb.Empty)); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}

func sending(id string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), signalsapi.RequestIDMetadata, id)
}

func TestACallIsLoggedUnderTheIdCoreSent(t *testing.T) {
	logs := applogtest.Capture(t)
	seen := ""
	said := func(ctx context.Context) error {
		seen = applog.RequestID(ctx)
		slog.InfoContext(ctx, "probe ran")
		return nil
	}
	conn := probeConn(t, &probe{unary: said, stream: said})

	for method, call := range map[string]func(context.Context, *grpc.ClientConn) error{probeDo: do, probeWatch: watch} {
		id := "req-" + uuid.NewString()[:8]
		if err := call(sending(id), conn); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		if seen != id {
			t.Errorf("%s: the handler's context carries %q, want the id core sent, %q", method, seen, id)
		}
		var mine []applogtest.Record
		for _, l := range logs.Named("probe ran") {
			if l.Text("request_id") == id {
				mine = append(mine, l)
			}
		}
		if len(mine) != 1 || mine[0].Text("method") != method || mine[0].Text("peer") == "" {
			t.Errorf("%s: want its line under %s with the method and the peer, logged:\n%s", method, id, logs)
		}
	}
}

// What a caller sends is only an id when it looks like one - anything else would put a caller's bytes on every log line
func TestACallWithNoIdOrAStrangeOneGetsOneOfItsOwn(t *testing.T) {
	applogtest.Capture(t)
	seen := ""
	conn := probeConn(t, &probe{unary: func(ctx context.Context) error { seen = applog.RequestID(ctx); return nil }})

	for name, ctx := range map[string]context.Context{
		"none sent":      context.Background(),
		"markup":         sending("<b>req</b>"),
		"too short":      sending("a"),
		"far too long":   sending(strings.Repeat("x", 200)),
		"spaces in it":   sending("not an id"),
		"an empty value": sending(""),
	} {
		seen = ""
		if err := do(ctx, conn); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := uuid.Parse(seen); err != nil {
			t.Errorf("%s: the call ran under %q, want an id of its own", name, seen)
		}
	}
}

// The net: a handler that returns a bare error would have answered UNKNOWN with the error's own text
func TestAnErrorThatIsNotAStatusIsLoggedWithItsCauseAndAnsweredInternal(t *testing.T) {
	for name, tc := range map[string]struct {
		err              error
		cause, code, cls string
	}{
		"a storage failure":                 {fmt.Errorf("load segment: %w", errors.New("pq: connection refused")), "pq: connection refused", "", ""},
		"a classified fault with its cause": {apperr.Internal("count members").Because(errors.New("clickhouse: read timeout")), "clickhouse: read timeout", "INTERNAL", "INTERNAL"},
	} {
		for method, call := range map[string]func(context.Context, *grpc.ClientConn) error{probeDo: do, probeWatch: watch} {
			logs := applogtest.Capture(t)
			fails := func(context.Context) error { return tc.err }
			err := call(sending("req-net"), probeConn(t, &probe{unary: fails, stream: fails}))

			st, _ := status.FromError(err)
			if st.Code() != codes.Internal || st.Message() != "internal error" {
				t.Errorf("%s over %s: answered %s %q, want Internal and nothing of the cause", name, method, st.Code(), st.Message())
			}
			lines := logs.Named("signals grpc error")
			if len(lines) != 1 {
				t.Fatalf("%s over %s: want one line, logged:\n%s", name, method, logs)
			}
			l := lines[0]
			if l.Level != slog.LevelError || l.Text("request_id") != "req-net" || l.Text("method") != method || !strings.Contains(l.Text("err"), tc.cause) ||
				l.Text("code") != tc.code || l.Text("class") != tc.cls {
				t.Errorf("%s over %s: want an Error line with the cause, the method and the request's id, logged:\n%s", name, method, logs)
			}
		}
	}
}

// The net answers by class too: a refusal a handler forgot to map still reaches the admin as the refusal it is, with its sentence, and is no line in the log
func TestAClassifiedRefusalNobodyMappedIsAnsweredByItsClass(t *testing.T) {
	logs := applogtest.Capture(t)
	refuses := func(context.Context) error { return fmt.Errorf("save: %w", apperr.Invalid("a segment needs a name")) }
	conn := probeConn(t, &probe{unary: refuses, stream: refuses})
	for method, call := range map[string]func(context.Context, *grpc.ClientConn) error{probeDo: do, probeWatch: watch} {
		st, _ := status.FromError(call(sending("req-unmapped"), conn))
		if st.Code() != codes.InvalidArgument || st.Message() != "save: a segment needs a name" {
			t.Errorf("%s: answered %s %q, want InvalidArgument with the refusal's sentence", method, st.Code(), st.Message())
		}
	}
	if n := len(logs.Named("signals grpc error")); n != 0 {
		t.Errorf("a refusal wrote %d error lines:\n%s", n, logs)
	}
}

// A status is the handler having decided what the caller is told: it leaves as it is, and a refusal is not a line in the log
func TestAStatusLeavesAsTheHandlerMadeIt(t *testing.T) {
	logs := applogtest.Capture(t)
	refuses := func(context.Context) error {
		return fmt.Errorf("segment %s: %w", "vip", status.Error(codes.NotFound, "no such segment"))
	}
	conn := probeConn(t, &probe{unary: refuses, stream: refuses})
	for method, call := range map[string]func(context.Context, *grpc.ClientConn) error{probeDo: do, probeWatch: watch} {
		st, _ := status.FromError(call(sending("req-refused"), conn))
		if st.Code() != codes.NotFound || !strings.Contains(st.Message(), "no such segment") {
			t.Errorf("%s: answered %s %q, want the handler's NotFound", method, st.Code(), st.Message())
		}
	}
	if n := len(logs.Named("signals grpc error")); n != 0 {
		t.Errorf("a refusal wrote %d error lines:\n%s", n, logs)
	}
}

// Recover sits outside everything, and the panic's line still says which request it was
func TestAPanicIsLoggedUnderTheRequestsId(t *testing.T) {
	for method, call := range map[string]func(context.Context, *grpc.ClientConn) error{probeDo: do, probeWatch: watch} {
		logs := applogtest.Capture(t)
		panics := func(context.Context) error { panic("the handler was holding a secret") }
		st, _ := status.FromError(call(sending("req-panic"), probeConn(t, &probe{unary: panics, stream: panics})))

		if st.Code() != codes.Internal || st.Message() != "internal error" {
			t.Errorf("%s: answered %s %q, want Internal with nothing of the panic", method, st.Code(), st.Message())
		}
		lines := logs.Named("signals grpc handler panic recovered")
		if len(lines) != 1 || lines[0].Level != slog.LevelError || lines[0].Text("request_id") != "req-panic" || lines[0].Text("method") != method || lines[0].Text("stack") == "" {
			t.Errorf("%s: want one Error line with the stack, the method and the request's id, logged:\n%s", method, logs)
		}
		if n := len(logs.Named("signals grpc error")); n != 0 {
			t.Errorf("%s: the panic was logged twice:\n%s", method, logs)
		}
	}
}

// The net sits over auth, not instead of it: the caller a token names is still on the handler's context
func TestTheChainStillPutsTheCallerOnTheContext(t *testing.T) {
	applogtest.Capture(t)
	admin := false
	conn := probeConn(t, &probe{unary: func(ctx context.Context) error { _, admin = auth.AdminFromContext(ctx); return nil }})

	if err := do(tokenCtx(t), conn); err != nil || !admin {
		t.Errorf("a signed call reached the handler with no admin on its context (err %v)", err)
	}
	if err := do(context.Background(), conn); err != nil || admin {
		t.Errorf("an unsigned call reached the handler as an admin (err %v)", err)
	}
}
