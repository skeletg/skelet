package wiring

import (
	"context"
	"log/slog"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/internal/sso"

	"github.com/google/uuid"
	"go.uber.org/fx"

	"github.com/skeletg/skelet/apps/backend/core/internal/ai"
	"github.com/skeletg/skelet/apps/backend/core/internal/backinstock"
	"github.com/skeletg/skelet/apps/backend/core/internal/cacheinvalidate"
	"github.com/skeletg/skelet/apps/backend/core/internal/cart"
	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/cms"
	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	"github.com/skeletg/skelet/apps/backend/core/internal/consent"
	"github.com/skeletg/skelet/apps/backend/core/internal/customer"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/download"
	"github.com/skeletg/skelet/apps/backend/core/internal/embedding"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/internal/giftcard"
	"github.com/skeletg/skelet/apps/backend/core/internal/inventory"
	"github.com/skeletg/skelet/apps/backend/core/internal/loyalty"
	"github.com/skeletg/skelet/apps/backend/core/internal/mailsend"
	"github.com/skeletg/skelet/apps/backend/core/internal/notification"
	"github.com/skeletg/skelet/apps/backend/core/internal/order"
	"github.com/skeletg/skelet/apps/backend/core/internal/ordercapture"
	"github.com/skeletg/skelet/apps/backend/core/internal/ordermail"
	"github.com/skeletg/skelet/apps/backend/core/internal/outbox"
	"github.com/skeletg/skelet/apps/backend/core/internal/payment"
	pluginhost "github.com/skeletg/skelet/apps/backend/core/internal/plugin"
	"github.com/skeletg/skelet/apps/backend/core/internal/pluginerase"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/internal/qna"
	"github.com/skeletg/skelet/apps/backend/core/internal/referral"
	"github.com/skeletg/skelet/apps/backend/core/internal/revalidate"
	"github.com/skeletg/skelet/apps/backend/core/internal/review"
	"github.com/skeletg/skelet/apps/backend/core/internal/scheduler"
	"github.com/skeletg/skelet/apps/backend/core/internal/shoptools"
	"github.com/skeletg/skelet/apps/backend/core/internal/signalsclient"
	"github.com/skeletg/skelet/apps/backend/core/internal/signalsclient/activity"
	"github.com/skeletg/skelet/apps/backend/core/internal/signalsclient/enroll"
	"github.com/skeletg/skelet/apps/backend/core/internal/signalsclient/roster"
	"github.com/skeletg/skelet/apps/backend/core/internal/storecredit"
	"github.com/skeletg/skelet/apps/backend/core/internal/subscription"
	"github.com/skeletg/skelet/apps/backend/core/internal/tracking"
	"github.com/skeletg/skelet/apps/backend/core/internal/urlrewrite"
	"github.com/skeletg/skelet/apps/backend/core/internal/webform"
	"github.com/skeletg/skelet/apps/backend/core/internal/webhook"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/email"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// The one call the entrypoint makes - every "what reacts when X fires" decision is below it, and registration order is load-bearing where sync priorities tie, so treat the sequence here as part of the contract
type subscriberDeps struct {
	fx.In
	Cart                *cart.Service
	Lifecycle           fx.Lifecycle
	Bus                 *events.Bus
	Outbox              *outbox.Outbox
	WebhookDispatcher   *webhook.Dispatcher
	Order               *order.Service
	Payment             *payment.Service
	RevalidateCli       *revalidate.Client
	RevalidateQueue     *revalidate.Queue
	URLRewrite          *urlrewrite.Service
	Config              *config.Service
	Flows               *enroll.Enroller
	OrderMail           *ordermail.Service
	Notification        *notification.Service
	Review              *review.Service
	AI                  *ai.Service
	Queries             *db.Queries
	Email               email.Sender
	TransactionalSender *mailsend.Sender
	SignalsClient       *signalsclient.Client
	Signals             SignalsEnabled
	Jobs                *scheduler.Service `optional:"true"`
	BackInStock         *backinstock.Service
	Customer            *customer.Service
	Consent             *consent.Service
	Tracking            *tracking.Service
	Channel             *channel.Service
	Catalog             *catalog.Service
	CMS                 *cms.Service
	QnA                 *qna.Service
	Promotion           *promotion.Service
	Tx                  *txrunner.Manager
	Embeddings          *embedding.Indexer

	Inventory    *inventory.Service // the order reactors - each subscribes itself, this only decides that they all do and in what order
	Giftcard     *giftcard.Service
	StoreCredit  *storecredit.Service
	Loyalty      *loyalty.Service
	Referral     *referral.Service
	Download     *download.Service
	Subscription *subscription.Service
	SSO          *sso.Service
}

func RegisterDomainSubscribers(d subscriberDeps) {
	bus := d.Bus
	registerEmbeddingSubscribers(bus, d.Embeddings)
	cart.RegisterOutboxTypes(d.Outbox)
	d.Cart.SetOutbox(d.Outbox)
	order.RegisterOutboxTypes(d.Outbox) // decoders first - the relay can't replay a type it can't materialize
	payment.RegisterOutboxTypes(d.Outbox)
	customer.RegisterOutboxTypes(d.Outbox)
	consent.RegisterOutboxTypes(d.Outbox)
	catalog.RegisterOutboxTypes(d.Outbox)
	qna.RegisterOutboxTypes(d.Outbox)
	shoptools.RegisterOutboxTypes(d.Outbox)
	d.Payment.SetOutbox(d.Outbox)  // gateway webhook events become durable - a 204 to Stripe means "will be applied", not "was published"
	d.Customer.SetOutbox(d.Outbox) // the roster pushes and the welcome flow hang off these, and a suite that is down when they fire has to get them on the relay's next pass
	d.Consent.SetOutbox(d.Outbox, d.Tx)
	d.QnA.SetEventBus(bus) // never wired before, so both qna webhooks registered but never fired
	d.QnA.SetOutbox(d.Outbox, d.Tx)
	d.Catalog.SetOutbox(d.Outbox)                                                                       // a category move re-renders the product URLs under it off the request, and a crash after commit mustn't lose that
	d.Outbox.SetDeadAlert(func(ctx context.Context, eventType string, rowID uuid.UUID, reason string) { // a dead row means a domain reaction (points, credit, capture) never ran - that needs an operator, not a log line
		if err := d.Notification.Create(ctx, notification.Input{
			Category:           notification.CategorySystem,
			Severity:           notification.SeverityCritical,
			Title:              "Event delivery gave up: " + eventType,
			Body:               "An event ran out of retries and is kept as dead, to be run again once its cause is fixed: " + reason,
			RequiredPermission: notification.PermSystem,
			EntityType:         "outbox_event",
			EntityID:           rowID.String(),
			DedupeKey:          "outbox_dead:" + rowID.String() + ":" + time.Now().UTC().Format("2006-01-02T15"), // by the hour: an event run again that dies again is told again, and a death told twice in one hour is told once
		}); err != nil {
			slog.ErrorContext(ctx, "outbox: alert for a dead event not sent", "event_type", eventType, "outbox_row", rowID, "err", err)
		}
	})

	registerEventSubscribers(bus, d.WebhookDispatcher, d.Order)
	registerEmailOptIns(bus, d.Consent)
	d.Tracking.Subscribe(bus, tracking.Readers{
		Orders: d.Order, Channels: d.Channel, Marketing: d.Consent, Customers: d.Customer, Products: d.Catalog, Coupons: d.Promotion,
	}) // the shop's own events to the platforms - independent of Signals
	d.Catalog.RegisterSubscribers(bus)
	subscribeOrderReactors(d)
	ordercapture.Register(bus, d.Order, d.Payment)
	purges, invalidate := cacheinvalidate.Register(bus, d.RevalidateCli, d.RevalidateQueue, d.URLRewrite, d.Config, d.CMS)
	pluginhost.SetStorefrontInvalidator(invalidate.Invalidate)                                             // a plugin's data on a record changed - core sends no event about it
	d.Lifecycle.Append(fx.Hook{OnStop: func(ctx context.Context) error { purges.Flush(ctx); return nil }}) // a purge gathered in the last second still goes out
	d.Flows.Subscribe(bus)
	// Owns the order-lifecycle mail: asks the flow engine first, sends directly when no flow took it.
	// Ahead of the conversion attribution below, which also listens on order.EventPlaced
	d.OrderMail.Register(bus)
	notification.NewNotifier(d.Notification).Register(bus) // admin inbox - domain events become store-ops notifications, live-pushed to dashboards over Valkey pub/sub
	review.RegisterSubscribers(bus, d.Review, d.AI.Enabled())
	companyreview.RegisterSubscribers(bus) // an erased or deleted customer's reviews went with them - the storefront's copy of the rating is refreshed
	shoptools.SubscribeToOrders(bus)       // the order a turn's cart became scores that turn's trace
	webform.RegisterSubmitEmails(bus, d.TransactionalSender)

	if !d.Signals {
		return // the Recorder no-ops anyway - skipping the subscribe also skips their per-event order lookups
	}
	var resync roster.Resync
	if d.Jobs != nil {
		resync = d.Jobs
	}
	roster.Register(bus, d.Queries, d.SignalsClient, resync) // keeps the suite's copy current between the 6-hourly sweeps
	activity.RegisterConversionAttribution(bus, d.SignalsClient)
	activity.NewTracker(d.SignalsClient, d.Order, d.Config, d.Queries).Subscribe(bus) // every customer-facing action onto the analytics spine, so the profile timeline reflects the whole journey
	d.BackInStock.Register(bus)                                                       // on restock, resolved customers enrol into the back_in_stock flow and guests get a direct mail
}

// Everything reacting to an order's lifecycle - all outbox-durable, so every handler here has to tolerate a replay
func subscribeOrderReactors(d subscriberDeps) {
	bus := d.Bus
	d.Inventory.SubscribeToOrderEvents(bus) // called after registerEventSubscribers - the pre-tx reservation shares sync priority 500 with the order.placing logger there, and equal priorities break the tie by registration order
	d.Inventory.SubscribeToCartEvents(bus)
	d.Giftcard.SubscribeToOrderEvents(bus)    // mints one redeemable card per gift-card line
	d.StoreCredit.SubscribeToOrderEvents(bus) // credits redeemed amounts back when an order is cancelled
	d.Loyalty.SubscribeToOrderEvents(bus)     // earned on placement, revoked on cancel or refund
	d.SSO.SubscribeToCustomerEvents(bus)      // a deleted or erased customer's outside identities go with them
	d.Referral.SubscribeToOrderEvents(bus)    // give-get payout on the referee's first order
	d.Download.SubscribeToOrderEvents(bus)    // grants the buyer access to a purchased product's downloads
	d.Download.SubscribeToCustomerEvents(bus) // a file shared with an account goes when the account does
	// What plugins keep about a customer goes with them, erased or deleted. The event only queues it and asks once -
	// a plugin that fails is asked again by the plugin-erasures job until it succeeds, without this event, and
	// everyone else subscribed to it, being delivered again
	owePluginErasures := func(ctx context.Context, customerID, channelID uuid.UUID, email string) error {
		if err := pluginerase.Enqueue(ctx, d.Queries, customerID, channelID, email); err != nil {
			return err
		}
		pluginerase.DrainCustomer(ctx, d.Queries, customerID, time.Now())
		return nil
	}
	bus.Subscribe(customer.EventErased, func(ctx context.Context, e events.Event) error {
		if ev, ok := e.(*customer.CustomerErased); ok {
			return owePluginErasures(ctx, ev.CustomerID, ev.ChannelID, ev.Email)
		}
		return nil
	})
	bus.Subscribe(customer.EventDeleted, func(ctx context.Context, e events.Event) error {
		if ev, ok := e.(*customer.CustomerDeleted); ok {
			return owePluginErasures(ctx, ev.CustomerID, ev.ChannelID, ev.Email)
		}
		return nil
	})
	d.Subscription.SubscribeToOrderEvents(bus)
}

// The demo loggers, the guest-order claim, and the payment→order settle bridge
func registerEventSubscribers(bus *events.Bus, webhookDispatcher *webhook.Dispatcher, orderSvc *order.Service) {
	bus.Subscribe(customer.EventRegistered, func(ctx context.Context, e events.Event) error { // async demo: log every new customer - fires post-commit, cannot abort
		evt := e.(*customer.CustomerRegistered)
		slog.InfoContext(ctx, "customer.registered", "customer_id", evt.CustomerID, "source", evt.Source, "tags", evt.Tags)
		return nil
	})

	// Keyed on EMAIL VERIFIED, never registration - registering proves nothing about owning the address, so claiming there would hand an attacker every guest order placed under any email they type; the emailed link is the proof
	bus.Subscribe(customer.EventEmailVerified, func(ctx context.Context, e events.Event) error {
		evt := e.(*customer.CustomerEmailVerified)
		n, err := orderSvc.ClaimGuestOrdersByEmail(ctx, evt.CustomerID, evt.Email, evt.ChannelID)
		if err != nil {
			slog.ErrorContext(ctx, "guest orders not claimed for a verified customer", "customer_id", evt.CustomerID, "err", err)
			return err // claim-by-email is idempotent, so the outbox replay just picks up whatever is still unclaimed
		}
		if n > 0 {
			slog.InfoContext(ctx, "guest orders claimed for a verified customer", "count", n, "customer_id", evt.CustomerID)
		}
		return nil
	})

	bus.Subscribe(customer.EventUpdated, func(ctx context.Context, e events.Event) error { // Async demo: log every admin customer update
		evt := e.(*customer.CustomerUpdated)
		slog.InfoContext(ctx, "customer.updated", "customer_id", evt.CustomerID, "changed", evt.ChangedFields, "source", evt.Source, "tags", evt.Tags)
		return nil
	})

	bus.Subscribe(order.EventPlaced, func(ctx context.Context, e events.Event) error { // async demo: log every placed order - subscribers that MUST run (payment capture, 3PL dispatch) should live behind an outbox, this async mode is best-effort
		evt := e.(*order.OrderPlaced)
		customer := "guest"
		if evt.CustomerID != nil {
			customer = evt.CustomerID.String()
		}
		slog.InfoContext(ctx, "order.placed", "order_id", evt.OrderID, "number", evt.OrderNumber, "customer", customer, "total_cents", evt.TotalCents, "currency", evt.Currency)
		return nil
	})

	// Moves an order off "unpaid" - service calls AND provider webhooks both publish here, and SettlePayment guards the transitions so it stays idempotent under webhook replay and out-of-order delivery
	settle := func(ctx context.Context, orderID uuid.UUID, status, ref string) error { // returns the failure so outbox-routed payment events replay - SettlePayment's transition guards make the retry idempotent
		if orderID == uuid.Nil || status == "" {
			return nil
		}
		if _, err := orderSvc.SettlePayment(ctx, orderID, status, ref); err != nil {
			slog.ErrorContext(ctx, "payment not settled for an order", "order_id", orderID, "status", status, "err", err)
			return err
		}
		return nil
	}
	// The hold goes on the ledger before the status moves - every capture is measured against the authorized total, so an order that reads "authorized" with no authorize row ships without being charged. Placement books its own hold; this is the only writer for one confirmed later, by a passed 3DS challenge or the gateway's webhook
	settleAuthorized := func(ctx context.Context, orderID uuid.UUID, amount int64, slug, ref string) error {
		if orderID == uuid.Nil {
			return nil
		}
		if err := orderSvc.EnsureAuthorization(ctx, orderID, amount, slug, ref); err != nil {
			slog.ErrorContext(ctx, "authorization not recorded for an order", "order_id", orderID, "err", err)
			return err
		}
		return settle(ctx, orderID, order.PaymentAuthorized, ref)
	}
	bus.Subscribe(payment.EventAuthorized, func(ctx context.Context, e events.Event) error {
		evt := e.(*payment.PaymentAuthorized)
		return settleAuthorized(ctx, evt.OrderID, evt.AmountCents, evt.ProviderSlug, evt.ProviderReference)
	})
	// Record the AMOUNT and let status derive - blind name mapping made a $10 goodwill refund mark a $500 order fully refunded, and a partial capture read as paid in full
	settleAmount := func(ctx context.Context, orderID uuid.UUID, kind string, amount int64, slug, ref string) error { // same replay contract as settle - SettleGatewayAmount dedupes per (kind, ref)
		if orderID == uuid.Nil {
			return nil
		}
		if amount <= 0 || ref == "" {
			fallback := order.PaymentPaid // No amount to reconcile against - fall back to the coarse label
			if kind == order.PaymentTxnRefund {
				fallback = order.PaymentRefunded
			}
			return settle(ctx, orderID, fallback, ref)
		}
		if _, err := orderSvc.SettleGatewayAmount(ctx, orderID, kind, amount, slug, ref); err != nil {
			slog.ErrorContext(ctx, "gateway settlement failed for an order", "kind", kind, "order_id", orderID, "err", err)
			return err
		}
		return nil
	}
	bus.Subscribe(payment.EventCaptured, func(ctx context.Context, e events.Event) error {
		evt := e.(*payment.PaymentCaptured)
		return settleAmount(ctx, evt.OrderID, order.PaymentTxnCapture, evt.AmountCents, evt.ProviderSlug, evt.ProviderReference)
	})
	bus.Subscribe(payment.EventRefunded, func(ctx context.Context, e events.Event) error {
		evt := e.(*payment.PaymentRefunded)
		return settleAmount(ctx, evt.OrderID, order.PaymentTxnRefund, evt.AmountCents, evt.ProviderSlug, evt.ProviderReference)
	})
	bus.Subscribe(payment.EventVoided, func(ctx context.Context, e events.Event) error {
		evt := e.(*payment.PaymentVoided)
		return settle(ctx, evt.OrderID, order.PaymentVoided, evt.ProviderReference)
	})
	bus.Subscribe(payment.EventProviderWebhook, func(ctx context.Context, e events.Event) error { // the path that settles an order when the gateway confirms out-of-band (Stripe client-confirm, Braintree settlement)
		evt := e.(*payment.ProviderWebhook)
		// settle by AMOUNT when the plugin reports one (a partial capture must not flip the whole order) - absent falls back to the old coarse label
		if kind, amountAware := providerWebhookTxnKind(evt.EventName); amountAware {
			return settleAmount(ctx, evt.OrderID, kind, evt.AmountCents, evt.ProviderSlug, evt.ProviderReference)
		}
		if evt.EventName == payment.EventAuthorized {
			return settleAuthorized(ctx, evt.OrderID, evt.AmountCents, evt.ProviderSlug, evt.ProviderReference)
		}
		return settle(ctx, evt.OrderID, paymentEventToOrderStatus(evt.EventName), evt.ProviderReference)
	})

	// Sync demo at priority 500 (middle tier) - abort the chain by returning an error; enrich the payload by mutating exported fields - runs pre-tx - if this returns an error, PlaceOrder returns it to the caller and no DB writes happen
	bus.SubscribeSync(order.EventPlacing, 500, func(ctx context.Context, e events.Event) error {
		evt := e.(*order.OrderPlacing)
		customer := "guest"
		if evt.CustomerID != nil {
			customer = evt.CustomerID.String()
		}
		slog.InfoContext(ctx, "order.placing", "customer", customer, "subtotal", evt.Subtotal, "lines", len(evt.Cart.Lines))
		return nil
	})

	// Async events get Subscribe (retried); sync events get SubscribeSync at 1000, after the demos at 500, where they can reject or mutate the payload
	for _, evt := range webhook.AllEvents() {
		switch evt.Kind {
		case webhook.KindAsync:
			bus.Subscribe(evt.Type, webhookDispatcher.Handler())
		case webhook.KindSync:
			bus.SubscribeSync(evt.Type, 1000, webhookDispatcher.SyncHandler())
		}
	}
}

// providerWebhookTxnKind picks the amount-aware settlement path for the two event names where a partial
// amount changes the outcome - everything else keeps plain name mapping
func providerWebhookTxnKind(eventName string) (kind string, amountAware bool) {
	switch eventName {
	case payment.EventCaptured:
		return order.PaymentTxnCapture, true
	case payment.EventRefunded:
		return order.PaymentTxnRefund, true
	}
	return "", false
}

func paymentEventToOrderStatus(eventName string) string { // maps the payment.* event names plugins emit to an order payment status - an empty string for unrecognized names, which the bridge treats as no-ops
	switch eventName {
	case payment.EventAuthorized:
		return order.PaymentAuthorized
	case payment.EventCaptured:
		return order.PaymentPaid
	case payment.EventRefunded:
		return order.PaymentRefunded
	case payment.EventVoided:
		return order.PaymentVoided
	}
	return ""
}

type emailOptIns interface {
	RecordEmailOptIn(ctx context.Context, channelID uuid.UUID, email, source, reference string) error
}

// A guest's checkout opt-in is kept under their address with the order number as proof, and never applied to an account -
// not even one whose owner later verifies the address, since anyone can tick the box at checkout under someone else's
// email. Owning the address proves who they are, not that they ticked it. Idempotent, so a replay is harmless
func registerEmailOptIns(bus *events.Bus, optIns emailOptIns) {
	bus.Subscribe(order.EventPlaced, func(ctx context.Context, e events.Event) error {
		evt := e.(*order.OrderPlaced)
		if !evt.MarketingOptIn {
			return nil
		}
		return optIns.RecordEmailOptIn(ctx, evt.ChannelID, evt.Email, consent.SourceCheckout, evt.OrderNumber)
	})
}
