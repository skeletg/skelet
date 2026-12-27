package order

import (
	"strings"
	"testing"
)

// The buyer's view of the timeline keeps the entries that are theirs and none of the operators' wording
func TestShopperEventsKeepTheBuyersEntriesOnly(t *testing.T) {
	timeline := []OrderEvent{
		{Type: "order_placed", Message: "Order placed by customer", ActorEmail: "ops@example.invalid"},
		{Type: "risk_hold", Message: "Order held for review: risk score 91 >= threshold 80"},
		{Type: "hold", Message: "Order placed on hold: card country mismatch, call customer"},
		{Type: "hold_released", Message: "Hold released - order returned to pending."},
		{Type: "payment_authorization_failed", Message: "Payment authorization failed (stripe): card_declined: insufficient_funds"},
		{Type: "stage_changed", Message: "Stage set to Awaiting stock"},
		{Type: eventStatusChanged, Message: statusChangedMessage(OrderStatusConfirmed)},
		{Type: "payment_recorded", Message: "Recorded 2300 cents by cash (ref: till 4)"},
		{Type: eventStatusChanged, Message: statusChangedMessage(OrderStatusFulfilled) + " UPS 1Z999"},
		{Type: "fulfillment_created", Message: "Shipment #1 created (fulfilled)."},
		{Type: "return_refunded", Message: "Return RMA-1 refunded 2300 cents to original payment (credit memo CM-1)."},
		{Type: eventStatusChanged, Message: "Status changed to somewhere_new"},
		{Type: eventStatusChanged, Message: "moved by hand"},
		{Type: "a_plugins_own_kind", Message: "internal note"},
	}
	got := ShopperEvents(timeline)
	want := []OrderEvent{
		{Type: "order_placed", Message: "Order placed"},
		{Type: "order_confirmed", Message: "Order confirmed"},
		{Type: "order_fulfilled", Message: "Order fulfilled"},
		{Type: "fulfillment_created", Message: "Shipment created"},
		{Type: "return_refunded", Message: "Return refunded"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d entries reach the buyer, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Type != w.Type || got[i].Message != w.Message {
			t.Errorf("entry %d = %s %q, want %s %q", i, got[i].Type, got[i].Message, w.Type, w.Message)
		}
		if got[i].ActorEmail != "" {
			t.Errorf("entry %d names who did it: %q", i, got[i].ActorEmail)
		}
	}
	for _, e := range got {
		for _, secret := range []string{"risk", "mismatch", "declined", "cents", "UPS", "Awaiting", "CM-1"} {
			if strings.Contains(e.Message, secret) {
				t.Errorf("the buyer's entry %q carries the operators' %q", e.Message, secret)
			}
		}
	}
}

// Every status an order can move to has a sentence for the buyer - a new status with none would vanish from their timeline
func TestEveryStatusHasABuyersSentence(t *testing.T) {
	for _, s := range Statuses() {
		if s == OrderStatusDraft { // a draft is never moved to, and never the buyer's to see
			continue
		}
		if shopperStatusText[s] == "" {
			t.Errorf("status %q has no sentence for the buyer", s)
		}
	}
}
