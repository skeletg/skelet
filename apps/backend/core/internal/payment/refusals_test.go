package payment

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Asking a gateway operation of a method that has no gateway is refused by the method's state, with a code of its own - an admin capturing a bank transfer is not a server fault
func TestAnOfflineMethodRefusesGatewayOperationsByItsState(t *testing.T) {
	p := &offlineProvider{slug: "bank_transfer"}
	ctx := context.Background()
	_, authErr := p.Authorize(ctx, AuthorizeRequest{})
	_, capErr := p.Capture(ctx, CaptureRequest{})
	_, refErr := p.Refund(ctx, RefundRequest{})
	_, voidErr := p.Void(ctx, VoidRequest{})
	_, hookErr := p.HandleWebhook(ctx, nil)
	for name, err := range map[string]error{"authorize": authErr, "capture": capErr, "refund": refErr, "void": voidErr, "webhook": hookErr} {
		if apperr.CodeOf(err) != "PAYMENT_METHOD_OFFLINE" || apperr.ClassOf(err) != apperr.ClassConflict {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
