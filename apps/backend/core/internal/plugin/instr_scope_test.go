package plugin

import (
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// A line logged inside a hook says which plugin and which hook, and still says which request - the scope is added to, not replaced
func TestALineLoggedInsideAHookNamesThePluginAndTheHook(t *testing.T) {
	orig := isEnabledFromContext
	t.Cleanup(func() { isEnabledFromContext = orig })
	isEnabledFromContext = func(context.Context, string, uuid.UUID) bool { return true }
	log := applogtest.Capture(t)

	var err error
	func() {
		ctx, finish, gateErr := Instrument(applog.WithRequestID(context.Background(), "rid-hook"), "test-plugin", "DoThing", uuid.Nil)
		defer finish(&err)
		if gateErr != nil {
			t.Fatalf("gate: %v", gateErr)
		}
		slog.WarnContext(ctx, "inside the hook")
		applog.From(ctx).Warn("inside the hook, through From")
	}()

	for _, msg := range []string{"inside the hook", "inside the hook, through From"} {
		recs := log.Named(msg)
		if len(recs) != 1 {
			t.Fatalf("%q logged %d times", msg, len(recs))
		}
		if r := recs[0]; r.Text("plugin") != "test-plugin" || r.Text("hook") != "DoThing" || r.Text("request_id") != "rid-hook" {
			t.Errorf("%q carries %v", msg, r.Attrs)
		}
	}
}
