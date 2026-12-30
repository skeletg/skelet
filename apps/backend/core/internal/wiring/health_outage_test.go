package wiring

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/skeletg/skelet/apps/backend/core/internal/health"
	"github.com/skeletg/skelet/apps/backend/core/lib/cache"
)

// The panel is the operator's: a Valkey that cannot be reached is shown with the refused dial, not only with the sentence a caller is answered
func TestTheHealthPanelSaysWhyValkeyIsUnreachable(t *testing.T) {
	client := cache.NameOutages(redis.NewClient(&redis.Options{Addr: "127.0.0.1:1", DialTimeout: 50 * time.Millisecond, MaxRetries: -1}))
	t.Cleanup(func() { _ = client.Close() })

	r := health.NewRegistry()
	registerDatastoreChecks(r, healthDeps{Infra: Infra{Valkey: client}})
	var found bool
	for _, g := range r.Run(context.Background(), time.Now()).Groups {
		for _, c := range g.Checks {
			if c.Key != "cache" {
				continue
			}
			found = true
			if c.Result.Status != health.StatusBad || c.Result.Detail != "unreachable" {
				t.Errorf("the check reads %+v", c.Result)
			}
			if !strings.Contains(c.Result.Hint, "the cache could not be reached") || !strings.Contains(c.Result.Hint, "127.0.0.1:1") {
				t.Errorf("the hint does not say why: %q", c.Result.Hint)
			}
		}
	}
	if !found {
		t.Fatal("no cache check ran")
	}
}
