package e2e

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/order"
)

// A gateway that has answered has held, taken or returned the money. What it answered is on the ledger even when the request that asked is over by then -
// the shopper closed the tab, the operation ran past its deadline. These end the request at the moment the gateway answers, which is the worst one

// leaving serves the app with every request's context cancellable, and hands back the function that ends the request being served
func leaving(t *testing.T, h *harness) (*httptest.Server, func()) {
	t.Helper()
	var (
		mu    sync.Mutex
		leave context.CancelFunc
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		mu.Lock()
		leave = cancel
		mu.Unlock()
		h.D.Root.ServeHTTP(w, r.WithContext(ctx))
	}))
	t.Cleanup(ts.Close)
	return ts, func() {
		mu.Lock()
		defer mu.Unlock()
		if leave != nil {
			leave()
		}
	}
}

// A superuser's bearer, for the payment mutations
func (h *harness) orderAdmin(t *testing.T, ts *httptest.Server) string {
	t.Helper()
	email := fmt.Sprintf("ledger-e2e-%d@example.com", time.Now().UnixNano())
	if err := h.D.Admin.CreateSuperuser(h.Ctx, email, "ledger-e2e-password-1", "Ledger", "Tester"); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	login, errs := h.adminGqlAuthed(t, ts, "", `mutation($e: String!, $p: String!) {
		adminLogin(input: {email: $e, password: $p}) { accessToken }
	}`, map[string]any{"e": email, "p": "ledger-e2e-password-1"})
	if len(errs) > 0 {
		t.Fatalf("adminLogin: %v", errs)
	}
	bearer, _ := login["adminLogin"].(map[string]any)["accessToken"].(string)
	if bearer == "" {
		t.Fatal("adminLogin returned no access token")
	}
	return bearer
}

func TestAnAuthorizationIsOnTheLedgerWhenTheShopperLeftAsTheGatewayAnswered(t *testing.T) {
	h := newHarness(t)
	f := h.gatewayStore(t, 5, 2600)
	cartID := h.NewGuestCart(t, f, 1)

	ctx, leave := context.WithCancel(channel.WithChannel(h.Ctx, &f.Channel))
	defer leave()
	fakeGW.whenAnswering(t, leave)

	gw, email := gwSlug, "left-"+uuid.NewString()[:8]+"@e2e.test"
	// The placement may or may not answer the caller who left; the order is committed before the gateway is asked, and the ledger is what is being checked
	_, _ = h.D.Order.PlaceOrder(ctx, order.PlaceOrderInput{
		Email:               email,
		CartID:              &cartID,
		BillingAddress:      e2eAddress(),
		ShippingAddress:     e2eAddress(),
		PaymentProviderSlug: &gw,
	})
	if ctx.Err() == nil {
		t.Fatal("the gateway was never asked, so nothing was tested")
	}

	var orderID uuid.UUID
	if err := h.D.DB.QueryRowContext(h.Ctx, `SELECT id FROM orders WHERE email = $1`, email).Scan(&orderID); err != nil {
		t.Fatalf("the order was not placed: %v", err)
	}
	if sums := h.LedgerByKind(t, orderID); sums[order.PaymentTxnAuthorize] != 2600 {
		t.Errorf("authorize ledger = %+v, want the 2600 the gateway is holding", sums)
	}
	h.Settle(t)
	if got := h.paymentStatus(t, orderID); got != "authorized" {
		t.Errorf("payment_status = %q, want authorized", got)
	}
}

func TestACaptureARefundAndAVoidAreOnTheLedgerWhenTheAdminLeftAsTheGatewayAnswered(t *testing.T) {
	h := newHarness(t)
	f := h.gatewayStore(t, 5, 2600)
	ts, leave := leaving(t, h)
	bearer := h.orderAdmin(t, ts)
	fakeGW.setCaptureRef("cap-left")
	t.Cleanup(func() { fakeGW.setCaptureRef("") })

	// The mutation's answer is lost with the request, by design of the test: what is read afterwards is the ledger
	ask := func(mutation string, id uuid.UUID) {
		t.Helper()
		_, _ = h.adminGqlAuthed(t, ts, bearer, mutation, map[string]any{"id": id.String()})
	}

	t.Run("capture", func(t *testing.T) {
		o := h.placeWithGateway(t, f)
		h.Settle(t)
		fakeGW.whenAnswering(t, leave)
		ask(`mutation($id: ID!) { capturePayment(orderId: $id) { id } }`, o.ID)
		if sums := h.LedgerByKind(t, o.ID); sums[order.PaymentTxnCapture] != 2600 {
			t.Errorf("capture ledger = %+v, want the 2600 the gateway took", sums)
		}
		if got := h.paymentStatus(t, o.ID); got != "paid" {
			t.Errorf("payment_status = %q, want paid", got)
		}
	})

	t.Run("refund", func(t *testing.T) {
		o := h.placeWithGateway(t, f)
		h.Settle(t)
		ask(`mutation($id: ID!) { capturePayment(orderId: $id) { id } }`, o.ID)
		if sums := h.LedgerByKind(t, o.ID); sums[order.PaymentTxnCapture] != 2600 {
			t.Fatalf("capture ledger = %+v, the refund has nothing to return", sums)
		}
		fakeGW.whenAnswering(t, leave)
		ask(`mutation($id: ID!) { refundPayment(orderId: $id, amount: 1000, reason: "e2e") { id } }`, o.ID)
		if sums := h.LedgerByKind(t, o.ID); sums[order.PaymentTxnRefund] != 1000 {
			t.Errorf("refund ledger = %+v, want the 1000 the gateway returned", sums)
		}
		if got := h.paymentStatus(t, o.ID); got != "partially_refunded" {
			t.Errorf("payment_status = %q, want partially_refunded", got)
		}
	})

	t.Run("void", func(t *testing.T) {
		o := h.placeWithGateway(t, f)
		h.Settle(t)
		fakeGW.whenAnswering(t, leave)
		ask(`mutation($id: ID!) { voidPayment(orderId: $id) { id } }`, o.ID)
		if sums := h.LedgerByKind(t, o.ID); sums[order.PaymentTxnVoid] != 2600 {
			t.Errorf("void ledger = %+v, want the 2600 hold the gateway let go", sums)
		}
		if got := h.paymentStatus(t, o.ID); got != "voided" {
			t.Errorf("payment_status = %q, want voided", got)
		}
	})
}
