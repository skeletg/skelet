package signalsgrpc

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	_ "github.com/skeletg/skelet/apps/backend/core/lib/dbconn" // registers what a database outage looks like, as the suite's process does when it opens its pool
)

// The suite's database being down is the suite being unavailable: core relays that as SIGNALS_UNAVAILABLE. Nobody in the handler classified the driver's error
func TestTheSuitesDatabaseBeingDownTravelsAsUnavailable(t *testing.T) {
	err := fmt.Errorf("list flows: %w", &pgconn.PgError{Severity: "FATAL", Code: "57P01", Message: "terminating connection due to administrator command"})
	logs := applogtest.Capture(t)
	st, _ := status.FromError(grpcErr(applog.WithRequestID(context.Background(), "req-db"), err))
	if st.Code() != codes.Unavailable || st.Message() != "the database could not be reached" {
		t.Errorf("answered %s %q", st.Code(), st.Message())
	}
	lines := logs.Named("signals grpc error")
	if len(lines) != 1 || lines[0].Level != slog.LevelError || lines[0].Text("dependency") != "database" || lines[0].Text("code") != "DATABASE_UNAVAILABLE" ||
		lines[0].Text("request_id") != "req-db" || !strings.Contains(lines[0].Text("err"), "administrator command") {
		t.Errorf("want one Error line naming the dependency and what the server said, logged:\n%s", logs)
	}

	// The same database answering a statement is the suite working: a fault in the handler, not an outage
	st, _ = status.FromError(grpcErr(context.Background(), fmt.Errorf("create flow: %w", &pgconn.PgError{Code: "23505", Message: "duplicate key"})))
	if st.Code() != codes.Internal {
		t.Errorf("a unique violation travelled as %s", st.Code())
	}
}
