package e2e

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/order"
	"github.com/skeletg/skelet/apps/backend/core/internal/wiring"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/sdk"
)

func (h *harness) cancelUnpaidAfter(t *testing.T, f *store, hours string) {
	t.Helper()
	scope := config.Scope{Kind: config.ScopeChannel, ChannelID: &f.Channel.ID}
	if _, err := h.D.Config.Set(h.Ctx, order.CfgCancelUnpaidAfterHours, hours, scope); err != nil {
		t.Fatalf("set %s: %v", order.CfgCancelUnpaidAfterHours, err)
	}
}

func (h *harness) placedHoursAgo(t *testing.T, orderID uuid.UUID, hours int) {
	t.Helper()
	if _, err := h.D.DB.ExecContext(h.Ctx, `UPDATE orders SET created_at = NOW() - make_interval(hours => $2) WHERE id = $1`, orderID, hours); err != nil {
		t.Fatalf("age order: %v", err)
	}
}

func (h *harness) sweepUnpaid(t *testing.T, f *store) {
	t.Helper()
	if err := wiring.CancelStaleUnpaidOrders(h.Ctx, []uuid.UUID{f.Channel.ID}, h.D.Config, h.D.Order, h.D.Payment, time.Now()); err != nil {
		t.Fatalf("unpaid order sweep: %v", err)
	}
	h.Settle(t)
}

func (h *harness) orderStatus(t *testing.T, orderID uuid.UUID) string {
	t.Helper()
	row, err := h.D.Queries.GetOrderByID(h.Ctx, orderID)
	if err != nil {
		t.Fatalf("re-read order: %v", err)
	}
	return row.Status
}

// Scenario: a declined card leaves the order placed and unpaid, holding the last unit. Nothing cancels it until the
// channel says how long to wait - then the sweep does, and the unit is back on sale
func TestAnOrderLeftUnpaidIsCancelledOnceTheChannelSetsALimit(t *testing.T) {
	h := newHarness(t)
	f := h.gatewayStore(t, 5, 2600)
	fakeGW.declineAuthorizations(t)
	o := h.placeWithGateway(t, f)
	h.Settle(t)
	h.placedHoursAgo(t, o.ID, 30)
	if got := h.ReservedFor(t, f); got != 1 {
		t.Fatalf("reserved = %v after placement, want 1", got)
	}

	h.sweepUnpaid(t, f)
	if got := h.orderStatus(t, o.ID); got == order.OrderStatusCancelled {
		t.Fatal("the sweep cancelled an order on a channel that never set a limit")
	}

	h.cancelUnpaidAfter(t, f, "48")
	h.sweepUnpaid(t, f)
	if got := h.orderStatus(t, o.ID); got == order.OrderStatusCancelled {
		t.Fatal("the sweep cancelled an order 30 hours old under a 48 hour limit")
	}

	h.cancelUnpaidAfter(t, f, "24")
	h.sweepUnpaid(t, f)
	if got := h.orderStatus(t, o.ID); got != order.OrderStatusCancelled {
		t.Fatalf("status = %q for an order 30 hours unpaid under a 24 hour limit, want cancelled", got)
	}
	if got := h.ReservedFor(t, f); got != 0 {
		t.Errorf("reserved = %v after the cancel, want the unit released", got)
	}
	if got := h.eventTypes(t, o.ID)["order_cancelled"]; got != 1 {
		t.Errorf("%d order_cancelled events, want 1 on the timeline", got)
	}

	h.sweepUnpaid(t, f) // a cancelled order has left the worklist
	if got := h.eventTypes(t, o.ID)["order_cancelled"]; got != 1 {
		t.Errorf("%d order_cancelled events after a second pass, want still 1", got)
	}
}

// Cash on delivery is unpaid until the courier hands the money over - that is the method working, not a payment that failed
func TestTheUnpaidSweepLeavesOfflineOrdersAlone(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 5, 2000)
	o := h.PlaceGuestCOD(t, f, 1)
	h.Settle(t)
	h.placedHoursAgo(t, o.ID, 300)
	h.cancelUnpaidAfter(t, f, "1")
	h.sweepUnpaid(t, f)
	if got := h.orderStatus(t, o.ID); got == order.OrderStatusCancelled {
		t.Fatal("the sweep cancelled a cash-on-delivery order")
	}
	if got := h.ReservedFor(t, f); got != 1 {
		t.Errorf("reserved = %v, want the unit still held", got)
	}
}

// Scenario: the shopper went off to the bank's page and no webhook came back. Before giving up on the order the sweep
// asks the gateway - an answer still in progress keeps it, a payment that went through settles it, and only one the
// gateway has nothing for is cancelled
func TestTheUnpaidSweepAsksTheGatewayBeforeCancelling(t *testing.T) {
	h := newHarness(t)
	f := h.gatewayStore(t, 5, 2600)
	fakeGW.parkAuthorizations(t)
	h.cancelUnpaidAfter(t, f, "1")

	pending := h.placeWithGateway(t, f)
	h.Settle(t)
	h.placedHoursAgo(t, pending.ID, 5)
	fakeGW.answerSync(sdk.SyncPaymentResult{State: sdk.PaymentStatePending})
	h.sweepUnpaid(t, f)
	if got := h.orderStatus(t, pending.ID); got == order.OrderStatusCancelled {
		t.Fatal("the sweep cancelled an order whose payment the gateway still has in progress")
	}

	fakeGW.answerSync(sdk.SyncPaymentResult{State: sdk.PaymentStateCaptured, CapturedCents: 2600})
	h.sweepUnpaid(t, f)
	if got := h.orderStatus(t, pending.ID); got == order.OrderStatusCancelled {
		t.Fatal("the sweep cancelled an order the gateway had taken the money for")
	}
	if got := h.paymentStatus(t, pending.ID); got != order.PaymentPaid {
		t.Errorf("payment_status = %q after the gateway reported the capture, want paid", got)
	}

	abandoned := h.placeWithGateway(t, f)
	h.Settle(t)
	h.placedHoursAgo(t, abandoned.ID, 5)
	fakeGW.answerSync(sdk.SyncPaymentResult{State: sdk.PaymentStateFailed})
	h.sweepUnpaid(t, f)
	if got := h.orderStatus(t, abandoned.ID); got != order.OrderStatusCancelled {
		t.Errorf("status = %q for an order whose payment failed at the gateway, want cancelled", got)
	}
	if got := h.orderStatus(t, pending.ID); got == order.OrderStatusCancelled {
		t.Error("the paid order was cancelled on a later pass")
	}
}
