package order

import (
	"testing"

	"github.com/google/uuid"
)

// The gateway ceiling is right for money a gateway holds and wrong for everything else - clamping gift-card refunds to it made gift-card, store-credit and COD orders un-refundable
func TestRefundCeiling(t *testing.T) {
	cases := []struct {
		name     string
		target   string
		totals   PaymentTotals
		tendered int64
		want     int64
	}{
		{"gateway order, nothing refunded yet", RefundTargetOriginal, PaymentTotals{Captured: 10_000}, 0, 10_000},
		{"gateway order, partly refunded", RefundTargetOriginal, PaymentTotals{Captured: 10_000, Refunded: 4_000}, 0, 6_000},
		{"gateway order, fully refunded", RefundTargetOriginal, PaymentTotals{Captured: 10_000, Refunded: 10_000}, 0, 0},

		// Covered entirely by gift card or store credit, so the ledger holds no capture to measure against
		{"gift-card target with an empty ledger", RefundTargetGiftCard, PaymentTotals{}, 10_000, 10_000},
		{"gift-card target, partly refunded", RefundTargetGiftCard, PaymentTotals{Refunded: 2_500}, 10_000, 7_500},
		{"gift-card target, fully refunded", RefundTargetGiftCard, PaymentTotals{Refunded: 10_000}, 10_000, 0},

		// Mixed tender - a gift-card refund reaches the whole total, a gateway one only its share
		{"mixed order via gateway", RefundTargetOriginal, PaymentTotals{Captured: 6_000}, 4_000, 6_000},
		{"mixed order via gift card", RefundTargetGiftCard, PaymentTotals{Captured: 6_000}, 4_000, 10_000},

		{"offline capture behaves like a card", RefundTargetOriginal, PaymentTotals{Captured: 10_000}, 0, 10_000},

		// A new gift card is store value handed out, so it can only return money that came in
		{"unpaid order to a gift card", RefundTargetGiftCard, PaymentTotals{}, 0, 0},
		{"authorized, never captured, to a gift card", RefundTargetGiftCard, PaymentTotals{Authorized: 10_000}, 0, 0},
		{"mixed order whose card share was never captured", RefundTargetGiftCard, PaymentTotals{Authorized: 6_000}, 4_000, 4_000},
		{"captured order to a gift card", RefundTargetGiftCard, PaymentTotals{Captured: 10_000}, 0, 10_000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := refundCeiling(c.target, c.totals, c.tendered); got != c.want {
				t.Errorf("refundCeiling(%q, %+v, %d) = %d, want %d", c.target, c.totals, c.tendered, got, c.want)
			}
		})
	}
}

// The exact shape of the bug - gift-card order, refund to a gift card, empty ledger
func TestRefundCeiling_GiftCardOrderCanBeRefundedToAGiftCard(t *testing.T) {
	if got := refundCeiling(RefundTargetGiftCard, PaymentTotals{}, 5_000); got != 5_000 {
		t.Fatalf("refundCeiling = %d, want what the gift card paid", got)
	}
	if got := refundCeiling(RefundTargetOriginal, PaymentTotals{}, 5_000); got != 0 {
		t.Errorf("gateway ceiling = %d, want 0 - no captured gateway money to return", got)
	}
}

// Returns and direct credit memos refund at this basis, so they have to agree line for line
func TestRefundUnitByLine(t *testing.T) {
	lineA, lineB := uuid.New(), uuid.New()
	mk := func(discount, tax, shipping, total int64) Order {
		return priced(Order{
			Lines: []OrderLine{
				{ID: lineA, UnitPrice: 1_000, Quantity: 2}, // 2000
				{ID: lineB, UnitPrice: 500, Quantity: 4},   // 2000
			},
			SubtotalAmount: 4_000,
			DiscountAmount: discount,
			TaxAmount:      tax,
			ShippingAmount: shipping,
			TotalAmount:    total,
		})
	}

	t.Run("no discount or tax refunds the unit price", func(t *testing.T) {
		got := refundUnitByLine(mk(0, 0, 0, 4_000))
		if got[lineA] != 1_000 || got[lineB] != 500 {
			t.Errorf("got %d / %d, want 1000 / 500", got[lineA], got[lineB])
		}
	})

	t.Run("order discount is spread proportionally", func(t *testing.T) {
		got := refundUnitByLine(mk(400, 0, 0, 3_600))
		if got[lineA] != 900 { // (2000 - 200) / 2
			t.Errorf("line A per-unit = %d, want 900", got[lineA])
		}
		if got[lineB] != 450 { // (2000 - 200) / 4
			t.Errorf("line B per-unit = %d, want 450", got[lineB])
		}
	})

	t.Run("tax-exclusive order adds tax to the basis", func(t *testing.T) {
		if got := refundUnitByLine(mk(0, 400, 0, 4_400))[lineA]; got != 1_100 {
			t.Errorf("line A per-unit = %d, want 1100 - tax-exclusive refunds return the tax", got)
		}
	})

	t.Run("tax-inclusive order does not add tax twice", func(t *testing.T) {
		o := mk(0, 400, 0, 4_000)
		o.TaxInclusive = true
		if got := refundUnitByLine(o)[lineA]; got != 1_000 {
			t.Errorf("line A per-unit = %d, want 1000 - inclusive prices already contain the tax", got)
		}
	})

	// A promotion on one product and two tax rates: the lines' own figures, where shares by subtotal would refund
	// line B part of a discount it never had and tax at a rate it was never charged
	t.Run("each line refunds its own discount and tax", func(t *testing.T) {
		o := mk(400, 290, 0, 3_890)
		o.Lines[0].DiscountCents, o.Lines[0].TaxCents = 400, 160 // 10% on the 1600 left
		o.Lines[1].DiscountCents, o.Lines[1].TaxCents = 0, 130   // 6.5% on 2000
		got := refundUnitByLine(o)
		if got[lineA] != 880 { // (2000 - 400 + 160) / 2
			t.Errorf("line A per-unit = %d, want 880", got[lineA])
		}
		if got[lineB] != 533 { // (2000 + 130) / 4, to the nearest cent
			t.Errorf("line B per-unit = %d, want 533", got[lineB])
		}
		if net := LineNet(o); net[lineA] != 1_600 || net[lineB] != 2_000 {
			t.Errorf("net sales = %d / %d, want 1600 / 2000", net[lineA], net[lineB])
		}
	})
}

func TestOfflineProviderSlug(t *testing.T) {
	// Stored on every offline ledger row and read back to decide whether a gateway call is needed - changing it is a data migration
	if OfflineProviderSlug != "offline" {
		t.Errorf("OfflineProviderSlug = %q, want %q", OfflineProviderSlug, "offline")
	}
}

func TestPaymentStatusAfterEdit(t *testing.T) {
	for name, c := range map[string]struct {
		current        string
		totals         PaymentTotals
		oldDue, newDue int64
		want           string
	}{
		"a captured order made dearer owes the difference":   {PaymentPaid, PaymentTotals{Captured: 2_500}, 2_500, 5_000, PaymentPartiallyCaptured},
		"an order tenders covered in full now owes money":    {PaymentPaid, PaymentTotals{}, 0, 2_500, PaymentUnpaid},
		"over-tendered before, still covered after":          {PaymentPaid, PaymentTotals{}, -500, 0, PaymentPaid},
		"made cheaper stays paid":                            {PaymentPaid, PaymentTotals{Captured: 5_000}, 5_000, 2_500, PaymentPaid},
		"same amount stays paid":                             {PaymentPaid, PaymentTotals{Captured: 5_000}, 5_000, 5_000, PaymentPaid},
		"paid by a gateway that reported no amount":          {PaymentPaid, PaymentTotals{}, 2_500, 5_000, PaymentPaid},
		"paid on an uncaptured hold reported without amount": {PaymentPaid, PaymentTotals{Authorized: 2_500}, 2_500, 5_000, PaymentPaid},
		"an unpaid order is already collectable":             {PaymentUnpaid, PaymentTotals{}, 2_500, 5_000, PaymentUnpaid},
		"an authorized order is already collectable":         {PaymentAuthorized, PaymentTotals{Authorized: 2_500}, 2_500, 5_000, PaymentAuthorized},
		"a refunded order is never reopened":                 {PaymentRefunded, PaymentTotals{Captured: 2_500, Refunded: 2_500}, 2_500, 5_000, PaymentRefunded},
	} {
		got, reopened := paymentStatusAfterEdit(c.current, c.totals, c.oldDue, c.newDue)
		if got != c.want || reopened != (c.want != c.current) {
			t.Errorf("%s: got %q (reopened %v), want %q", name, got, reopened, c.want)
		}
	}
}
