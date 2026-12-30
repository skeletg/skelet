package flow

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// A run that fails to send is advanced by a call core made, and its line has to be found from that call's id: the request's, or the scheduler run's
func TestAFailedSendIsLoggedUnderTheCallsIdWithItsRun(t *testing.T) {
	logs := applogtest.Capture(t)
	repo := newFakeRepo()
	svc := mailingService(repo, &failingMailbox{err: errors.New("dial tcp: i/o timeout")}, &sendLog{})
	f := mailingFlow(repo, true)
	run := FlowRun{ID: uuid.New(), FlowID: f.ID, CustomerID: uuid.New(), CurrentNodeID: "m", Status: RunActive}

	ctx := applog.WithRequestID(context.Background(), "req-advance")
	if err := svc.advanceWithFlow(ctx, run, f, true); err != nil {
		t.Fatal(err)
	}
	lines := logs.Named("flow: send failed, retrying")
	if len(lines) != 1 {
		t.Fatalf("want one retry line, logged:\n%s", logs)
	}
	l := lines[0]
	if l.Level != slog.LevelWarn || l.Text("request_id") != "req-advance" || l.Text("flow_run_id") != run.ID.String() || l.Text("err") == "" || l.Text("retry_at") == "" {
		t.Errorf("want a Warn line with the call's id, the run, the cause and when it is tried again, logged:\n%s", logs)
	}
}
