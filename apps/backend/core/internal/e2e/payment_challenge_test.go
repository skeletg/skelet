package e2e

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/order"
)

func (h *harness) shipEverything(t *testing.T, orderID uuid.UUID) {
	t.Helper()
	for _, status := range []string{"confirmed", "processing"} {
		if _, err := h.D.Order.UpdateStatus(h.Ctx, orderID, status); err != nil {
			t.Fatalf("advance to %s: %v", status, err)
		}
	}
	if _, err := h.D.Order.FulfillRemaining(h.Ctx, orderID, "", "", 0); err != nil {
		t.Fatalf("fulfill: %v", err)
	}
	h.Settle(t)
}

// Scenario: the bank asks for a 3DS challenge, so placement records no hold. The shopper passes it and the storefront
// finalizes - the hold has to reach the ledger then, or shipping the order captures nothing
func TestAnOrderAuthorizedAfterAChallengeIsCapturedWhenItShips(t *testing.T) {
	h := newHarness(t)
	f := h.gatewayStore(t, 5, 2600)
	fakeGW.setCaptureRef("")
	fakeGW.parkAuthorizations(t)
	o := h.placeWithGateway(t, f)
	h.Settle(t)
	if got := h.LedgerByKind(t, o.ID)[order.PaymentTxnAuthorize]; got != 0 {
		t.Fatalf("authorize ledger = %d while the challenge is still open, want nothing held", got)
	}

	fakeGW.completeChallenge()
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	finalize := fmt.Sprintf(`mutation { finalizeOrderPayment(orderId: %q) }`, o.ID)
	data, errs := h.gqlAs(t, ts, f.Channel.ID.String(), finalize, nil)
	if len(errs) > 0 || data["finalizeOrderPayment"] != true {
		t.Fatalf("finalizeOrderPayment = %v, errors %v", data["finalizeOrderPayment"], errs)
	}
	h.Settle(t)
	if got := h.paymentStatus(t, o.ID); got != order.PaymentAuthorized {
		t.Fatalf("payment_status = %q after the challenge passed, want authorized", got)
	}
	if got := h.LedgerByKind(t, o.ID)[order.PaymentTxnAuthorize]; got != 2600 {
		t.Fatalf("authorize ledger = %d after the challenge passed, want the 2600 the gateway holds", got)
	}

	// A second finalize is a shopper reloading the return page - the hold is booked once
	if _, errs := h.gqlAs(t, ts, f.Channel.ID.String(), finalize, nil); len(errs) > 0 {
		t.Fatalf("repeat finalize: %v", errs)
	}
	h.Settle(t)
	if got := h.LedgerByKind(t, o.ID)[order.PaymentTxnAuthorize]; got != 2600 {
		t.Fatalf("authorize ledger = %d after a repeat finalize, want it booked once", got)
	}

	h.shipEverything(t, o.ID)
	if got := h.paymentStatus(t, o.ID); got != order.PaymentPaid {
		t.Errorf("payment_status = %q after shipping, want paid", got)
	}
	if got := h.LedgerByKind(t, o.ID)[order.PaymentTxnCapture]; got != 2600 {
		t.Errorf("capture ledger = %d after shipping, want 2600", got)
	}
}

// Scenario: the same parked order, but the gateway's webhook is what reports the hold - and reports it twice, the
// second time under a reference of its own
func TestAnOrderAuthorizedByWebhookIsCapturedWhenItShips(t *testing.T) {
	h := newHarness(t)
	f := h.gatewayStore(t, 5, 2600)
	fakeGW.setCaptureRef("")
	fakeGW.parkAuthorizations(t)
	o := h.placeWithGateway(t, f)
	h.Settle(t)

	webhook := func(ref string) {
		t.Helper()
		body := `{"order_id":"` + o.ID.String() + `","event":"payment.authorized","ref":"` + ref + `"}`
		req := httptest.NewRequest("POST", "/api/v1/payments/webhook/"+gwSlug, strings.NewReader(body))
		if err := h.D.Payment.DispatchWebhook(h.Ctx, gwSlug, req); err != nil {
			t.Fatalf("webhook: %v", err)
		}
		h.Settle(t)
	}
	webhook("gw-hold-1")
	webhook("gw-hold-1")
	webhook("gw-hold-2")
	if got := h.paymentStatus(t, o.ID); got != order.PaymentAuthorized {
		t.Fatalf("payment_status = %q after the authorized webhook, want authorized", got)
	}
	if got := h.LedgerByKind(t, o.ID)[order.PaymentTxnAuthorize]; got != 2600 {
		t.Fatalf("authorize ledger = %d, want one hold of 2600 however often the gateway reports it", got)
	}

	h.shipEverything(t, o.ID)
	if got := h.paymentStatus(t, o.ID); got != order.PaymentPaid {
		t.Errorf("payment_status = %q after shipping, want paid", got)
	}
	if got := h.LedgerByKind(t, o.ID)[order.PaymentTxnCapture]; got != 2600 {
		t.Errorf("capture ledger = %d after shipping, want 2600", got)
	}
}

// Scenario: an order authorized before holds confirmed after checkout were recorded - it reads "authorized" and its
// ledger is empty. Shipping it books the hold the status describes and captures against it
func TestAnAuthorizedOrderWithNoHoldOnTheLedgerIsStillCaptured(t *testing.T) {
	h := newHarness(t)
	f := h.gatewayStore(t, 5, 2600)
	fakeGW.setCaptureRef("")
	o := h.placeWithGateway(t, f)
	h.Settle(t)
	if _, err := h.D.DB.ExecContext(h.Ctx, `DELETE FROM order_payment_transactions WHERE order_id = $1`, o.ID); err != nil {
		t.Fatalf("empty the ledger: %v", err)
	}
	if got := h.paymentStatus(t, o.ID); got != order.PaymentAuthorized {
		t.Fatalf("payment_status = %q, want authorized", got)
	}

	h.shipEverything(t, o.ID)
	if got := h.paymentStatus(t, o.ID); got != order.PaymentPaid {
		t.Errorf("payment_status = %q after shipping, want paid", got)
	}
	sums := h.LedgerByKind(t, o.ID)
	if sums[order.PaymentTxnAuthorize] != 2600 || sums[order.PaymentTxnCapture] != 2600 {
		t.Errorf("ledger = %+v, want a hold and a capture of 2600 each", sums)
	}
}
