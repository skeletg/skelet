package graphqlx_test

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/skeletg/skelet/apps/backend/core/internal/graphqlx"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	_ "github.com/skeletg/skelet/apps/backend/core/lib/dbconn" // registers what a database outage looks like, as every process that opens a pool does
)

// A resolver that hands up the driver's own error for a database that is down - nobody on the way classified it - answers that the database is down, and the log and the reporter say which dependency
func TestADatabaseThatIsDownAnswersDatabaseUnavailable(t *testing.T) {
	err := fmt.Errorf("list products: %w", &pgconn.PgError{Severity: "FATAL", Code: "57P03", Message: "the database system is starting up"})
	log := applogtest.Capture(t)
	rep := &captured{}
	ctx := resolverCtx("Products", ast.Query, "Query", "products")

	admin := graphqlx.Presenter(graphqlx.SurfaceAdmin, graphqlx.WithReporter(rep))(ctx, err)
	if admin.Extensions["code"] != "DATABASE_UNAVAILABLE" || admin.Extensions["class"] != "UNAVAILABLE" || admin.Extensions["retryable"] != true {
		t.Errorf("extensions = %v", admin.Extensions)
	}
	if admin.Message != "the database could not be reached" {
		t.Errorf("the admin read %q", admin.Message)
	}
	r := log.Named("graphql error")
	if len(r) != 1 || r[0].Text("dependency") != "database" || r[0].Level != slog.LevelError {
		t.Fatalf("logged %s", log)
	}
	if got := r[0].Text("err"); !strings.Contains(got, "the database system is starting up") || !strings.Contains(got, "list products") {
		t.Errorf("what the server said is not on the line: %q", got)
	}
	if len(rep.errors) != 1 || rep.errors[0].Code != "DATABASE_UNAVAILABLE" {
		t.Fatalf("reported %+v", rep.errors)
	}
	if dep, ok := apperr.DependencyOf(rep.errors[0]); !ok || dep != apperr.DepDatabase {
		t.Errorf("the reporter cannot tell which dependency: %q", dep)
	}

	front := graphqlx.Presenter(graphqlx.SurfaceFront)(ctx, err)
	if front.Message != "internal error" || front.Extensions["code"] != "DATABASE_UNAVAILABLE" || front.Extensions["retryable"] != true {
		t.Errorf("the storefront read %q with %v", front.Message, front.Extensions)
	}

	// The same server, answering a statement, is not down
	violation := fmt.Errorf("create product: %w", &pgconn.PgError{Code: "23505", Message: "duplicate key value violates unique constraint"})
	if got := graphqlx.Presenter(graphqlx.SurfaceAdmin)(ctx, violation); got.Extensions["code"] == "DATABASE_UNAVAILABLE" || got.Extensions["retryable"] != nil {
		t.Errorf("a unique violation read as an outage: %v", got.Extensions)
	}
}
