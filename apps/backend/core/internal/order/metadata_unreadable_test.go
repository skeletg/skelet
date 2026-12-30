package order

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// An order whose metadata does not decode loads without its tracking and its plugin values. Nothing else ever says so, so the line has to name the order and carry the request that read it
func TestAnOrderWhoseMetadataDoesNotDecodeIsNamedInTheLog(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(applog.Scoped(slog.NewTextHandler(&buf, nil))))
	t.Cleanup(func() { slog.SetDefault(prev) })
	ctx := applog.WithRequestID(context.Background(), "req-42")

	whole := uuid.New()
	if shopper, meta := decodeMetadata(ctx, whole, []byte(`["not", "an", "object"]`)); shopper != nil || meta != nil {
		t.Errorf("metadata that is not an object read as (%v, %v)", shopper, meta)
	}
	half := uuid.New()
	shopper, meta := decodeMetadata(ctx, half, []byte(`{"tracking": "not a snapshot", "acme.slot": "morning"}`))
	if shopper != nil || meta["acme.slot"] != "morning" {
		t.Errorf("a broken tracking half = (%v, %v), want no shopper and the plugin's value kept", shopper, meta)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d lines logged, want one per broken value:\n%s", len(lines), buf.String())
	}
	for i, want := range [][]string{
		{"level=WARN", "column=orders.metadata ", "row=" + whole.String(), "request_id=req-42"},
		{"level=WARN", "column=orders.metadata.tracking", "row=" + half.String(), "request_id=req-42"},
	} {
		for _, part := range want {
			if !strings.Contains(lines[i], part) {
				t.Errorf("line %d lacks %q:\n%s", i+1, part, lines[i])
			}
		}
	}
}
