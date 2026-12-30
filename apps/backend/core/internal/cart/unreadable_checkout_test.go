package cart

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/sqlc-dev/pqtype"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// A cart column that does not decode reads as unset, so the shopper is asked again rather than the cart failing to load. The shopper sees a form that forgot their address; the log has to say which cart and which column
func TestACartColumnThatDoesNotDecodeReadsAsUnsetAndIsNamedInTheLog(t *testing.T) {
	var buf strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(applog.Scoped(slog.NewTextHandler(&buf, nil))))
	t.Cleanup(func() { slog.SetDefault(prev) })
	ctx := applog.WithRequestID(context.Background(), "req-9")
	cartID := uuid.New()

	broken := pqtype.NullRawMessage{RawMessage: []byte(`"an address is an object"`), Valid: true}
	if a := decodeAddress(ctx, "carts.shipping_address", cartID, broken); a != nil {
		t.Errorf("a broken address read as %+v, want unset", a)
	}
	if d := decodeDeliveries(ctx, cartID, []byte(`[1, 2]`)); d != nil {
		t.Errorf("broken deliveries read as %v, want unset", d)
	}
	if a := decodeAddress(ctx, "carts.billing_address", cartID, pqtype.NullRawMessage{}); a != nil {
		t.Errorf("a null address read as %+v", a)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d lines logged, want one per broken column and none for the null one:\n%s", len(lines), buf.String())
	}
	for i, column := range []string{"carts.shipping_address", "carts.deliveries"} {
		for _, part := range []string{"level=WARN", "column=" + column, "row=" + cartID.String(), "request_id=req-9"} {
			if !strings.Contains(lines[i], part) {
				t.Errorf("line %d lacks %q:\n%s", i+1, part, lines[i])
			}
		}
	}
}
