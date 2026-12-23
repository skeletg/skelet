package e2e

import (
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/giftcard"
	"github.com/skeletg/skelet/apps/backend/core/internal/order"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// Scenario: a gift card is a TENDER, not a discount - the total stands, the card drains inside
// the placement tx, and cancellation restores it exactly once even when the durable event replays
func TestGiftCardTenderAndCancelRestore(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 5, 3000)
	card, err := h.D.Giftcard.Issue(h.Ctx, giftcard.IssueInput{CurrencyCode: "USD", Amount: 1000})
	if err != nil {
		t.Fatalf("issue gift card: %v", err)
	}

	cartID := h.NewGuestCart(t, f, 1)
	o, err := h.TryPlace(t, f.Channel, cartID, func(in *order.PlaceOrderInput) {
		in.GiftCardCodes = []string{card.Code}
	})
	if err != nil {
		t.Fatalf("place with gift card: %v", err)
	}
	if o.GiftCardAmount != 1000 {
		t.Errorf("gift_card_amount = %d, want 1000", o.GiftCardAmount)
	}
	if bal, _ := h.giftcardBalance(card.Code); bal != 0 {
		t.Errorf("card balance after redeem = %d, want 0", bal)
	}
	h.Settle(t)

	h.Cancel(t, o.ID)
	h.Settle(t)
	if bal, _ := h.giftcardBalance(card.Code); bal != 1000 {
		t.Errorf("card balance after cancel = %d, want 1000 restored", bal)
	}

	// The exactly-once proof: a second full delivery must see "already restored" and add nothing
	h.RearmOutbox(t, "order.cancelled", o.ID.String(), 1)
	h.Settle(t)
	if bal, _ := h.giftcardBalance(card.Code); bal != 1000 {
		t.Errorf("card balance after replayed cancel = %d, want still 1000", bal)
	}
}

// Scenario: a card covering the whole total places the order PAID with no payment provider at all
func TestGiftCardFullCoverPlacesPaid(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 5, 2000)
	card, err := h.D.Giftcard.Issue(h.Ctx, giftcard.IssueInput{CurrencyCode: "USD", Amount: 5000})
	if err != nil {
		t.Fatalf("issue gift card: %v", err)
	}

	cartID := h.NewGuestCart(t, f, 1)
	o, err := h.TryPlace(t, f.Channel, cartID, func(in *order.PlaceOrderInput) {
		in.GiftCardCodes = []string{card.Code}
		in.PaymentProviderSlug = nil // fully tendered - the PAYMENT_REQUIRED guard must not fire
	})
	if err != nil {
		t.Fatalf("place fully covered: %v", err)
	}
	if o.PaymentStatus != "paid" || o.GiftCardAmount != 2000 {
		t.Errorf("payment/gift = %q/%d, want paid/2000", o.PaymentStatus, o.GiftCardAmount)
	}
	if bal, _ := h.giftcardBalance(card.Code); bal != 3000 {
		t.Errorf("card balance = %d, want 3000 left", bal)
	}
	h.Settle(t)
}

// Scenario: a REFUND reverses rewards, never tenders - restoring the card here would pay the
// customer twice (the memo already returns the money)
func TestRefundDoesNotRestoreTenders(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 5, 3000)
	card, err := h.D.Giftcard.Issue(h.Ctx, giftcard.IssueInput{CurrencyCode: "USD", Amount: 1000})
	if err != nil {
		t.Fatalf("issue gift card: %v", err)
	}
	cartID := h.NewGuestCart(t, f, 1)
	o, err := h.TryPlace(t, f.Channel, cartID, func(in *order.PlaceOrderInput) {
		in.GiftCardCodes = []string{card.Code}
	})
	if err != nil {
		t.Fatalf("place with gift card: %v", err)
	}
	h.Settle(t)

	if _, err := h.D.Order.RecordOfflinePayment(h.Ctx, order.RecordOfflinePaymentInput{
		OrderID: o.ID, Method: "cod", Reference: "e2e-cash",
	}); err != nil {
		t.Fatalf("collect balance: %v", err)
	}
	intent, err := h.D.Order.RecordCreditMemoIntent(h.Ctx, order.IssueCreditMemoInput{
		OrderID: o.ID, AdjustmentRefundCents: 999_999, // clamps to the 2000 captured
	})
	if err != nil {
		t.Fatalf("memo intent: %v", err)
	}
	if _, _, err := h.D.Order.FinalizeCreditMemo(h.Ctx, intent.Txn.ID, true, "manual"); err != nil {
		t.Fatalf("finalize memo: %v", err)
	}
	h.Settle(t)

	if bal, _ := h.giftcardBalance(card.Code); bal != 0 {
		t.Errorf("card balance after refund = %d, want 0 - refunds must not restore tenders", bal)
	}
}

// Scenario: buying gift-card products mints one card per unit once the order is paid, exactly once under replay
// Cash on delivery places unpaid - a card minted at placement was spendable before anyone paid for it
func TestGiftCardPurchaseMintsOncePerUnit(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 5, 1000)
	gc := h.AddGiftcardProduct(t, f, 1500)

	cartID := h.NewGuestCartSKU(t, f, gc.SKU, 2)
	o, err := h.TryPlace(t, f.Channel, cartID)
	if err != nil {
		t.Fatalf("place gift card purchase: %v", err)
	}
	h.Settle(t)
	if unpaid, _ := h.D.Queries.ListGiftCardsByIssuedOrder(h.Ctx, uuid.NullUUID{UUID: o.ID, Valid: true}); len(unpaid) != 0 {
		t.Fatalf("an unpaid cash-on-delivery order minted %d cards", len(unpaid))
	}
	h.collectCOD(t, o.ID)

	minted, err := h.D.Queries.ListGiftCardsByIssuedOrder(h.Ctx, uuid.NullUUID{UUID: o.ID, Valid: true})
	if err != nil {
		t.Fatalf("minted cards: %v", err)
	}
	if len(minted) != 2 {
		t.Fatalf("minted %d cards for qty 2, want one per unit", len(minted))
	}
	for _, c := range minted {
		if c.Balance != 1500 {
			t.Errorf("minted card balance = %d, want the 1500 unit price", c.Balance)
		}
	}

	h.RearmOutbox(t, "order.placed", o.ID.String(), 1)
	h.Settle(t)
	after, err := h.D.Queries.ListGiftCardsByIssuedOrder(h.Ctx, uuid.NullUUID{UUID: o.ID, Valid: true})
	if err != nil {
		t.Fatalf("minted cards after replay: %v", err)
	}
	if len(after) != 2 {
		t.Errorf("replay minted extra cards: %d, want still 2", len(after))
	}
}

// Scenario: store credit as a tender for a registered customer, restored exactly once on cancel
func TestStoreCreditTenderAndCancelRestore(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 5, 3000)
	email := "cust-" + uuid.NewString()[:8] + "@e2e.test"
	c, err := h.D.Customer.Register(h.Ctx, f.Channel.ID, email, "password123", "E2E", "Customer", nil)
	if err != nil {
		t.Fatalf("register customer: %v", err)
	}
	if _, err := h.D.StoreCredit.Adjust(h.Ctx, c.ID, 800, "USD", "e2e grant", auth.Actor{}); err != nil {
		t.Fatalf("grant credit: %v", err)
	}

	cartID := h.NewCustomerCart(t, f, c.ID, f.Product.SKU, 1)
	o, err := h.TryPlace(t, f.Channel, cartID, func(in *order.PlaceOrderInput) {
		in.CustomerID = &c.ID
		in.Email = email
		in.UseStoreCredit = true
	})
	if err != nil {
		t.Fatalf("place with store credit: %v", err)
	}
	if o.StoreCreditAmount != 800 {
		t.Errorf("store_credit_amount = %d, want 800", o.StoreCreditAmount)
	}
	if bal, _ := h.D.StoreCredit.Balance(h.Ctx, c.ID, "USD"); bal != 0 {
		t.Errorf("credit balance after placement = %d, want 0", bal)
	}
	h.Settle(t)

	h.Cancel(t, o.ID)
	h.Settle(t)
	if bal, _ := h.D.StoreCredit.Balance(h.Ctx, c.ID, "USD"); bal != 800 {
		t.Errorf("credit balance after cancel = %d, want 800 restored", bal)
	}

	h.RearmOutbox(t, "order.cancelled", o.ID.String(), 1)
	h.Settle(t)
	if bal, _ := h.D.StoreCredit.Balance(h.Ctx, c.ID, "USD"); bal != 800 {
		t.Errorf("credit balance after replayed cancel = %d, want still 800", bal)
	}
}

// Scenario: cancelling a paid gift-card order takes its cards back - zeroed and disabled, so they can't be spent after the money is returned
func TestCancellingAGiftCardOrderRevokesItsCards(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 5, 1000)
	gc := h.AddGiftcardProduct(t, f, 1500)
	o, err := h.TryPlace(t, f.Channel, h.NewGuestCartSKU(t, f, gc.SKU, 1))
	if err != nil {
		t.Fatalf("place gift card purchase: %v", err)
	}
	h.Settle(t)
	h.collectCOD(t, o.ID)
	minted, err := h.D.Queries.ListGiftCardsByIssuedOrder(h.Ctx, uuid.NullUUID{UUID: o.ID, Valid: true})
	if err != nil || len(minted) != 1 {
		t.Fatalf("minted %d cards (%v), want 1", len(minted), err)
	}

	h.Cancel(t, o.ID)
	h.Settle(t)
	card, err := h.D.Giftcard.GetByID(h.Ctx, minted[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if card.Balance != 0 || card.Status != giftcard.StatusDisabled {
		t.Fatalf("a cancelled order's card is %s with %d left, want disabled and empty", card.Status, card.Balance)
	}
}

// Scenario: two gift cards bought on one order, one of them refunded. The order is only partly refunded, so nothing
// revokes "the order's cards" - the refunded unit's card has to go on its own, and only that one
func TestRefundingOneGiftCardRevokesThatCardOnly(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 5, 1000)
	gc := h.AddGiftcardProduct(t, f, 1500)
	o, err := h.TryPlace(t, f.Channel, h.NewGuestCartSKU(t, f, gc.SKU, 2))
	if err != nil {
		t.Fatalf("place gift card purchase: %v", err)
	}
	h.Settle(t)
	h.collectCOD(t, o.ID)

	standing := func() (active, revoked int) {
		t.Helper()
		minted, err := h.D.Queries.ListGiftCardsByIssuedOrder(h.Ctx, uuid.NullUUID{UUID: o.ID, Valid: true})
		if err != nil {
			t.Fatalf("minted cards: %v", err)
		}
		for _, c := range minted {
			switch {
			case c.Status == giftcard.StatusDisabled && c.Balance == 0:
				revoked++
			case c.Status == giftcard.StatusActive && c.Balance == 1500:
				active++
			default:
				t.Errorf("card %s is %s with %d left", c.ID, c.Status, c.Balance)
			}
		}
		return active, revoked
	}
	if active, revoked := standing(); active != 2 || revoked != 0 {
		t.Fatalf("before any refund: %d active, %d revoked, want 2 and 0", active, revoked)
	}

	refundOne := func() {
		t.Helper()
		intent, err := h.D.Order.RecordCreditMemoIntent(h.Ctx, order.IssueCreditMemoInput{
			OrderID: o.ID,
			Lines:   []order.CreditMemoLineInput{{OrderLineID: o.Lines[0].ID, Quantity: 1}},
		})
		if err != nil {
			t.Fatalf("refund one card: %v", err)
		}
		if _, _, err := h.D.Order.FinalizeCreditMemo(h.Ctx, intent.Txn.ID, true, "manual"); err != nil {
			t.Fatalf("finalize: %v", err)
		}
		h.Settle(t)
	}
	refundOne()
	if got := h.paymentStatus(t, o.ID); got != order.PaymentPartiallyRefunded {
		t.Fatalf("payment_status = %q after refunding one of two cards, want partially_refunded", got)
	}
	if active, revoked := standing(); active != 1 || revoked != 1 {
		t.Fatalf("after refunding one card: %d active, %d revoked, want 1 and 1", active, revoked)
	}

	h.RearmOutbox(t, "order.refunded", o.ID.String(), 1)
	h.Settle(t)
	if active, revoked := standing(); active != 1 || revoked != 1 {
		t.Fatalf("after a replayed refund event: %d active, %d revoked, want still 1 and 1", active, revoked)
	}

	refundOne()
	if active, revoked := standing(); active != 0 || revoked != 2 {
		t.Fatalf("after refunding both cards: %d active, %d revoked, want 0 and 2", active, revoked)
	}
}
