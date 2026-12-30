package signalsclient

import (
	"context"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/signalsapi"
)

func sentID(ctx context.Context) []string {
	md, _ := metadata.FromOutgoingContext(ctx)
	return md.Get(signalsapi.RequestIDMetadata)
}

// One id finds a request in both processes' logs only if core sends the one it is logging with
func TestACallCarriesTheIdItIsMadeUnder(t *testing.T) {
	run := applog.NewRun(context.Background(), "job")
	for name, tc := range map[string]struct {
		ctx  context.Context
		want string
	}{
		"a request":                   {applog.WithRequestID(context.Background(), "req-1"), "req-1"},
		"a job or a worker run":       {run, applog.Value(run, "run_id")},
		"a request started by a run":  {applog.WithRequestID(run, "req-2"), "req-2"},
		"nothing that has an id, yet": {context.Background(), ""},
	} {
		var unary, stream []string
		_ = requestIDUnary()(tc.ctx, "/m", nil, nil, nil, func(ctx context.Context, _ string, _, _ any, _ *grpc.ClientConn, _ ...grpc.CallOption) error {
			unary = sentID(ctx)
			return nil
		})
		_, _ = requestIDStream()(tc.ctx, &grpc.StreamDesc{}, nil, "/m", func(ctx context.Context, _ *grpc.StreamDesc, _ *grpc.ClientConn, _ string, _ ...grpc.CallOption) (grpc.ClientStream, error) {
			stream = sentID(ctx)
			return nil, nil
		})
		for kind, got := range map[string][]string{"unary": unary, "stream": stream} {
			if tc.want == "" && len(got) != 0 {
				t.Errorf("%s, %s: sent %v, want no id at all", name, kind, got)
			}
			if tc.want != "" && (len(got) != 1 || got[0] != tc.want) {
				t.Errorf("%s, %s: sent %v, want %q", name, kind, got, tc.want)
			}
		}
	}
	if applog.Value(run, "run_id") == "" {
		t.Fatal("the run has no id to send")
	}
}
