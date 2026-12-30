package analytics

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	signalsdb "github.com/skeletg/skelet/apps/backend/signals/internal/db/sqlc"
)

// Every beacon reads the roster, and a stale one refreshes behind the read in a goroutine of its own. A refresh that panics used to end the beacon
// surface; now the loaded set keeps answering, the panic is logged, and a later read may start the refresh again
func TestARosterRefreshThatPanicsLeavesTheLoadedSetServing(t *testing.T) {
	logs := applogtest.Capture(t)
	channel := uuid.New()
	c := &ChannelRoster{qs: signalsdb.New(nil)} // no database behind the queries: the refresh dereferences nil
	c.set.Store(&channelSet{
		active: map[uuid.UUID]bool{channel: true}, entries: map[uuid.UUID]ChannelEntry{channel: {}},
		defaultID: channel, loadedAt: time.Now().Add(-2 * channelRosterTTL),
	})

	if id, ok := c.Default(context.Background()); !ok || id != channel {
		t.Fatalf("Default = %v, %v: the stale set was not served while it refreshed", id, ok)
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(logs.Named("goroutine panicked")) == 0 || c.loading.Load() {
		if time.Now().After(deadline) {
			t.Fatalf("the refresh neither logged its panic nor let go of the roster; logged:\n%s", logs)
		}
		time.Sleep(5 * time.Millisecond)
	}
	rec := logs.Named("goroutine panicked")[0]
	if rec.Level != slog.LevelError || rec.Text("what") != "channel roster: refresh" || rec.Text("stack") == "" {
		t.Errorf("the panic record does not say what was running, or where: %+v", rec)
	}
	if id, ok := c.Default(context.Background()); !ok || id != channel {
		t.Errorf("Default = %v, %v after the panic: the loaded set is gone", id, ok)
	}
	// That read found the set still stale and nobody refreshing it, so it started the refresh again
	for len(logs.Named("goroutine panicked")) < 2 || c.loading.Load() {
		if time.Now().After(deadline) {
			t.Fatalf("no second refresh after the first panicked: the roster would stay stale for good; logged:\n%s", logs)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
