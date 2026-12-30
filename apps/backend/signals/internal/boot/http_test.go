package boot

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// The probe's body is what an orchestrator reads, so it stays one plain line; what failed is in the log, under the request's id
func TestAFailedProbeKeepsItsBodyAndSaysWhyInTheLog(t *testing.T) {
	logs := applogtest.Capture(t)
	ran := []string{}
	ok := func(name string) func(context.Context) error {
		return func(context.Context) error { ran = append(ran, name); return nil }
	}
	h := healthz(
		healthCheck{"signals db unavailable", ok("db")},
		healthCheck{"clickhouse unavailable", nil}, // a process with no ClickHouse
		healthCheck{"ingest queue not draining", func(context.Context) error {
			return errors.New("dial tcp 10.0.0.4:6379: connect: connection refused")
		}},
		healthCheck{"never reached", ok("after")},
	)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	h(rec, req.WithContext(applog.WithRequestID(req.Context(), "req-probe")))

	if rec.Code != http.StatusServiceUnavailable || strings.TrimSpace(rec.Body.String()) != "ingest queue not draining" {
		t.Errorf("answered %d %q, want 503 with the failing check's line and nothing of the cause", rec.Code, rec.Body)
	}
	if len(ran) != 1 || ran[0] != "db" {
		t.Errorf("ran %v, want the checks before the failing one and none after", ran)
	}
	lines := logs.Named("health check failed")
	if len(lines) != 1 || lines[0].Level != slog.LevelWarn || lines[0].Text("request_id") != "req-probe" ||
		lines[0].Text("check") != "ingest queue not draining" || !strings.Contains(lines[0].Text("err"), "10.0.0.4") {
		t.Errorf("want one Warn line with the check, the cause and the request's id, logged:\n%s", logs)
	}
}

func TestAHealthyProbeAnswersOkAndLogsNothing(t *testing.T) {
	logs := applogtest.Capture(t)
	rec := httptest.NewRecorder()
	healthz(healthCheck{"signals db unavailable", func(context.Context) error { return nil }})(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" || len(logs.Records()) != 0 {
		t.Errorf("answered %d %q and logged:\n%s", rec.Code, rec.Body, logs)
	}
}
