package signalsgrpc

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/url"
	"sync"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	signalsv1 "github.com/skeletg/skelet/apps/backend/core/signalsapi/v1"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics/spinech"
	"github.com/skeletg/skelet/apps/backend/signals/internal/chtest"
)

// The way to ClickHouse, which a test can cut: every connection the store makes passes through it, and stop closes the door and every connection already through it
type cutLine struct {
	ln net.Listener

	mu    sync.Mutex
	conns []net.Conn
}

func lineTo(t *testing.T, upstream string) *cutLine {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &cutLine{ln: ln}
	t.Cleanup(l.stop)
	go func() {
		for {
			down, err := ln.Accept()
			if err != nil {
				return
			}
			up, err := net.Dial("tcp", upstream)
			if err != nil {
				_ = down.Close()
				continue
			}
			l.mu.Lock()
			l.conns = append(l.conns, down, up)
			l.mu.Unlock()
			go func() { _, _ = io.Copy(up, down); _ = up.Close() }()
			go func() { _, _ = io.Copy(down, up); _ = down.Close() }()
		}
	}()
	return l
}

func (l *cutLine) stop() {
	_ = l.ln.Close()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, c := range l.conns {
		_ = c.Close()
	}
	l.conns = nil
}

// ClickHouse going away under a running suite: the read that needed it answers Unavailable with the store's own sentence, which core relays as a suite it may ask
// again, and the log names the dependency with what the driver said. Nobody in the handler or the store's read classified anything
func TestClickHouseGoingAwayTravelsAsUnavailable(t *testing.T) {
	dsn := chtest.DSN(t)
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	line := lineTo(t, u.Host)
	u.Host = line.ln.Addr().String()

	spine, err := spinech.New(context.Background(), u.String())
	if err != nil {
		t.Fatalf("clickhouse spine through the line: %v", err)
	}
	t.Cleanup(func() { _ = spine.Close() })
	synapse := signalsv1.NewSynapseServiceClient(testConnWith(t, Deps{ServiceKeys: testKeys, Analytics: analytics.NewRecorder(nil, spine)}))
	overview := func() error {
		_, err := synapse.GetSynapseOverview(tokenCtx(t), &signalsv1.GetSynapseOverviewRequest{ChannelId: uuid.NewString()})
		return err
	}

	if err := overview(); err != nil {
		t.Fatalf("with ClickHouse there, the overview answered %v", err)
	}

	line.stop()
	logs := applogtest.Capture(t)
	st, _ := status.FromError(overview())
	if st.Code() != codes.Unavailable || st.Message() != "the analytics store could not be reached" {
		t.Fatalf("with ClickHouse gone, the overview answered %s %q", st.Code(), st.Message())
	}
	lines := logs.Named("signals grpc error")
	if len(lines) != 1 || lines[0].Text("dependency") != "analytics" || lines[0].Text("code") != "ANALYTICS_UNAVAILABLE" || lines[0].Text("err") == "" {
		t.Errorf("want one line naming the dependency and what the driver said, logged:\n%s", logs)
	}
}

// ClickHouse answering with an exception is the suite working on a query it got wrong: a fault, as before
func TestAQueryClickHouseRefusesIsStillAFault(t *testing.T) {
	err := fmt.Errorf("synapse overview: %w", &clickhouse.Exception{Code: 60, Name: "DB::Exception", Message: "Table default.no_such_table does not exist"})
	if st, _ := status.FromError(grpcErr(context.Background(), err)); st.Code() != codes.Internal || st.Message() != internalMessage {
		t.Errorf("a refused query travelled as %s %q", st.Code(), st.Message())
	}
}
