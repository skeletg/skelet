package webhook

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// A delivery is made by a worker, seconds or hours after the request that caused it and in another process. The id of
// that request rides the queue row, so the record of every attempt - and every line the worker writes - is found by it
func TestADeliveryRemembersTheRequestBehindIt(t *testing.T) {
	conn := testdb.Require(t)
	resetCircuits()
	defer resetCircuits()
	var failing atomic.Bool
	failing.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if failing.Load() {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()

	repo := NewRepository(db.New(conn), txrunner.New(conn), nil)
	svc := NewService(repo)
	d := NewDispatcher(svc, nil)
	worker := NewQueueWorker(svc, d)
	event := "test.request_id." + uuid.NewString()
	wh, err := repo.Create(context.Background(), CreateInput{
		Name: "request-id", TargetURL: srv.URL, Kind: KindAsync, EventTypes: []string{event},
		FailurePolicy: FailClosed, PayloadVersion: PayloadVersionV1,
	}, "whsec_test")
	if err != nil {
		t.Fatalf("create webhook: %v", err)
	}
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM webhooks WHERE id = $1`, wh.ID) })
	queued := func() sql.NullString {
		t.Helper()
		var id sql.NullString
		if err := conn.QueryRow(`SELECT request_id FROM webhook_queue WHERE webhook_id = $1 AND status = 'pending'`, wh.ID).Scan(&id); err != nil {
			t.Fatalf("read the queue row: %v", err)
		}
		return id
	}
	lastDelivery := func() (sql.NullString, bool) {
		t.Helper()
		var id sql.NullString
		var ok bool
		if err := conn.QueryRow(`SELECT request_id, success FROM webhook_deliveries WHERE webhook_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, wh.ID).Scan(&id, &ok); err != nil {
			t.Fatalf("read the delivery record: %v", err)
		}
		return id, ok
	}

	request := "req-" + uuid.NewString()
	if err := d.dispatchAsync(applog.WithRequestID(context.Background(), request), &plainEvent{event}); err != nil {
		t.Fatal(err)
	}
	if got := queued(); got.String != request {
		t.Fatalf("the queue row holds request id %q, want %q", got.String, request)
	}

	// The attempt about to be made is the last on the ladder, so the worker has something to say about the row
	if _, err := conn.Exec(`UPDATE webhook_queue SET attempts = $1 WHERE webhook_id = $2`, maxQueueAttempts-1, wh.ID); err != nil {
		t.Fatal(err)
	}
	log := applogtest.Capture(t)
	if n := worker.RunOnce(context.Background()); n != 1 { // the worker's own context knows nothing of the request
		t.Fatalf("the worker took %d rows, want 1", n)
	}

	if got, ok := lastDelivery(); got.String != request || ok {
		t.Fatalf("the failed attempt is recorded with request id %q (success %v), want %q", got.String, ok, request)
	}
	dead := log.Named("webhook: queue item dead after its last attempt")
	if len(dead) != 1 {
		t.Fatalf("want one line for the dead letter, got:\n%s", log)
	}
	if dead[0].Level != slog.LevelError || dead[0].Text("request_id") != request || dead[0].Text("webhook_id") != wh.ID.String() || dead[0].Text("run") != "webhook" {
		t.Fatalf("the dead letter is not logged under the request behind it: %+v", dead[0])
	}

	// An event no request was behind - a job's - stores no id, on the queue row or on the record
	failing.Store(false)
	if err := d.dispatchAsync(context.Background(), &plainEvent{event}); err != nil {
		t.Fatal(err)
	}
	if got := queued(); got.Valid {
		t.Fatalf("a queue row with no request behind it holds %q, want NULL", got.String)
	}
	if n := worker.RunOnce(context.Background()); n != 1 {
		t.Fatalf("the worker took %d rows, want 1", n)
	}
	if got, ok := lastDelivery(); got.Valid || !ok {
		t.Fatalf("a delivery with no request behind it is recorded with %q (success %v), want NULL and a success", got.String, ok)
	}
}
