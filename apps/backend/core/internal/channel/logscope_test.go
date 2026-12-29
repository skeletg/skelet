package channel

import (
	"context"
	"log/slog"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

func TestTheChannelARequestResolvedIsInTheLogScope(t *testing.T) {
	log := applogtest.Capture(t)
	id := uuid.New()
	slog.WarnContext(WithChannel(context.Background(), &Channel{ID: id, Slug: "eu", Name: "Europe"}), "scoped")
	slog.WarnContext(WithChannel(context.Background(), nil), "global")

	if r := log.Named("scoped")[0]; r.Text("channel_id") != id.String() || len(r.Attrs) != 1 {
		t.Errorf("the line carries %v, want the channel's id and nothing else", r.Attrs)
	}
	if r := log.Named("global")[0]; len(r.Attrs) != 0 {
		t.Errorf("a request that resolved no channel logs %v", r.Attrs)
	}
}
