package order

import "strings"

// The sentence a status change writes on the timeline, and the one ShopperEvents reads the new status back from - kept together so the two can't drift
const statusChangedPrefix = "Status changed to "

func statusChangedMessage(status string) string { return statusChangedPrefix + status }

const eventStatusChanged = "order_status_changed"

// What each kind of entry says to the buyer. The timeline is the operators' log: an entry's own message is written for them and carries what they need - a hold's reason, a risk score, a gateway's raw error, a payment reference, a workflow stage - none of which is the buyer's to read. So the buyer gets the kinds listed here, each with this sentence in place of the operator's. A kind not listed, a plugin's included, stays in the dashboard
var shopperEventText = map[string]string{
	"order_placed":        "Order placed",
	"order_cancelled":     "Order cancelled",
	"fulfillment_created": "Shipment created",
	"return_requested":    "Return requested",
	"return_approved":     "Return approved",
	"return_rejected":     "Return declined",
	"return_received":     "Return received",
	"return_refunded":     "Return refunded",
	"credit_memo_issued":  "Refund issued",
}

// A status change reaches the buyer as its own kind, order_<status>, so a storefront can say it in its language without reading the message
var shopperStatusText = map[string]string{
	OrderStatusPending:            "Order received",
	OrderStatusConfirmed:          "Order confirmed",
	OrderStatusProcessing:         "Order being prepared",
	OrderStatusPartiallyFulfilled: "Order partly fulfilled",
	OrderStatusFulfilled:          "Order fulfilled",
	OrderStatusCancelled:          "Order cancelled",
	OrderStatusOnHold:             "Order on hold",
}

// ShopperEvents is the part of an order's timeline its buyer may read, in the timeline's order: the kinds in shopperEventText, and status changes as order_<status>. Type and Message are rewritten for the buyer, and who did it is dropped; the rest of each entry is as recorded
func ShopperEvents(events []OrderEvent) []OrderEvent {
	out := make([]OrderEvent, 0, len(events))
	for _, e := range events {
		kind, text := e.Type, shopperEventText[e.Type]
		if e.Type == eventStatusChanged {
			// the status is the first word after the prefix - a fulfilment's carrier and tracking number, or a cancellation hook's note, follow it
			status, _, _ := strings.Cut(strings.TrimPrefix(e.Message, statusChangedPrefix), " ")
			if !strings.HasPrefix(e.Message, statusChangedPrefix) || shopperStatusText[status] == "" {
				continue
			}
			kind, text = "order_"+status, shopperStatusText[status]
		}
		if text == "" {
			continue
		}
		out = append(out, OrderEvent{ID: e.ID, OrderID: e.OrderID, Type: kind, Message: text, CreatedAt: e.CreatedAt})
	}
	return out
}
