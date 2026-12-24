package flow

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/google/uuid"

	emailpkg "github.com/skeletg/skelet/apps/backend/core/lib/email"
	"github.com/skeletg/skelet/apps/backend/core/signalsapi"
	"github.com/skeletg/skelet/apps/backend/signals/internal/emailtemplate"
)

var (
	errEmailNotFound   = errors.New("flow: send_email node references a missing library email")
	errNoOrderSnapshot = errors.New("flow: run carries no order snapshot to render from")
)

// flowTransactional reports whether the flow is designated transactional (its
// sends bypass the marketing-consent gate) - Parsed from the trigger config
func flowTransactional(f Flow) bool {
	if len(f.TriggerConfig) == 0 {
		return false
	}
	var tc TriggerConfig
	if json.Unmarshal(f.TriggerConfig, &tc) != nil {
		return false
	}
	return tc.Transactional && signalsapi.CanBeTransactional(f.TriggerType)
}

// Whether a run of the flow is the mail of the moment it started on, so that core keeps its own back. Two things have to hold. The
// flow is transactional: anything else skips guests, customers who haven't opted in and suppressed addresses, and is a follow-up,
// not the receipt or the reset link. And every way through it reaches a send-email step: a split with one side that sends nothing
// would leave that side's customers with no mail from anyone.
// A flow that doesn't qualify still runs - the customer gets core's mail and whatever the flow sends
func sendsTheMomentsMail(f Flow) bool {
	if !flowTransactional(f) {
		return false
	}
	trig, ok := f.Graph.triggerNode()
	if !ok {
		return false
	}
	walking := map[string]bool{}
	var always func(id string) bool
	always = func(id string) bool {
		n, ok := f.Graph.node(id)
		if !ok || walking[id] {
			return false
		}
		if n.Type == NodeSendEmail {
			return true
		}
		ways := f.Graph.ways(n)
		if len(ways) == 0 || (n.Type == NodeSplit && len(ways) < 2) {
			return false // the path ends here, or one side of the split does
		}
		walking[id] = true
		defer delete(walking, id)
		for _, next := range ways {
			if !always(next) {
				return false
			}
		}
		return true
	}
	return always(trig.ID)
}

// orderIDFromRun extracts the order id carried in the run context (Nil if none)
func orderIDFromRun(run FlowRun) uuid.UUID {
	if len(run.Context) == 0 {
		return uuid.Nil
	}
	var rc map[string]any
	if json.Unmarshal(run.Context, &rc) != nil {
		return uuid.Nil
	}
	s, _ := rc["order_id"].(string)
	id, err := uuid.Parse(s)
	if err != nil {
		return uuid.Nil
	}
	return id
}

// chosenEmail returns the library email the send_email node renders: the
// node's referenced library email in the run's language, or one built from its inline content
func (s *Service) chosenEmail(ctx context.Context, ch Store, node Node, locale string) (emailtemplate.LibraryEmail, bool) {
	if id := strings.TrimSpace(node.Data.EmailID); id != "" {
		e, ok := s.ownEmail(ctx, ch.ID, id)
		if ok {
			e, _ = s.tmpl.Localize(ctx, e, locale)
		}
		return e, ok
	}
	return emailtemplate.LibraryEmail{
		ChannelID: ch.ID, Subject: node.Data.Subject, Blocks: node.Data.Blocks, Styles: node.Data.Styles,
	}, true
}

// renderOrderEmail renders the node's chosen email from the snapshot the enrollment carried, so the
// order_items / order_totals / tracking / shipping_address blocks populate without reading the order back
func (s *Service) renderOrderEmail(ctx context.Context, ch Store, f Flow, node Node, run FlowRun, locale string) (string, string, string, error) {
	snap, ok := orderSnapshotFromRun(run)
	if !ok {
		return "", "", "", errNoOrderSnapshot
	}
	e, ok := s.chosenEmail(ctx, ch, node, locale)
	if !ok {
		return "", "", "", errEmailNotFound
	}
	store := storefrontURL(ch)
	// The roster's name is the customer-facing one core resolved from its branding settings, never the
	// operator's internal channel label
	storeName := ch.Name
	switch f.TriggerType {
	case TriggerOrderShipped:
		return s.tmpl.RenderStoredOrderShipment(ctx, ch.ID, e, emailpkg.OrderShipmentData{
			StoreName: storeName, OrderNumber: snap.Number, FirstName: snap.FirstName,
			Carrier: snap.Carrier, TrackingNumber: snap.TrackingNumber,
			Lines: snap.Lines, Currency: snap.Currency, StorefrontURL: store,
		})
	case TriggerOrderCancelled:
		return s.tmpl.RenderStoredOrderCancellation(ctx, ch.ID, e, emailpkg.OrderCancellationData{
			StoreName: storeName, OrderNumber: snap.Number, FirstName: snap.FirstName, StorefrontURL: store,
		})
	case TriggerPaymentRefunded:
		return s.tmpl.RenderStoredOrderRefund(ctx, ch.ID, e, emailpkg.OrderRefundData{
			StoreName: storeName, OrderNumber: snap.Number, FirstName: snap.FirstName,
			Currency: snap.Currency, RefundedAmount: snap.RefundedAmount, StorefrontURL: store,
		})
	default: // order_placed → confirmation
		return s.tmpl.RenderStoredOrderConfirmation(ctx, ch.ID, e, emailpkg.OrderConfirmationData{
			StoreName: storeName, OrderNumber: snap.Number, FirstName: snap.FirstName, Currency: snap.Currency,
			Lines: snap.Lines, Subtotal: snap.Subtotal, Discount: snap.Discount,
			Shipping: snap.Shipping, Fees: snap.Fees, Tax: snap.Tax, TaxIncluded: snap.TaxIncluded, Total: snap.Total,
			ShipTo: snap.ShipTo, StorefrontURL: store,
		})
	}
}

func hasOrderSnapshot(run FlowRun) bool {
	_, ok := orderSnapshotFromRun(run)
	return ok
}

// The snapshot the enrollment stored - a run without one predates the field or was enrolled by
// something that never had an order, and rendering an order email from nothing is worse than not sending
func orderSnapshotFromRun(run FlowRun) (emailpkg.OrderSnapshot, bool) {
	if len(run.Context) == 0 {
		return emailpkg.OrderSnapshot{}, false
	}
	var rc struct {
		Order *emailpkg.OrderSnapshot `json:"order"`
	}
	if json.Unmarshal(run.Context, &rc) != nil || rc.Order == nil {
		return emailpkg.OrderSnapshot{}, false
	}
	return *rc.Order, true
}

// The language a run's email goes out in - the one its moment carried (the order's, or the storefront the shopper was
// on), else the one the customer last signed in with. Empty sends the email as written
func runLocale(run FlowRun, cust Contact) string {
	var rc map[string]any
	if len(run.Context) > 0 && json.Unmarshal(run.Context, &rc) == nil {
		if l, _ := rc[signalsapi.PayloadLocale].(string); l != "" {
			return l
		}
	}
	return cust.Locale
}
