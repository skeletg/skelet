// Package order is order logic - placement, lifecycle transitions, admin workflows - Orders are post-purchase records, and pre-purchase state lives in cart
package order

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// A confirmed order, prices in cents - CustomerID is nil for guests, and Email is both the receipt address and the second half of the (id, email) bearer credential for unauthenticated detail lookups
// TaxIncluded is an order whose tax sits inside its prices - the receipt says "includes tax" instead of adding a line
func (o Order) TaxIncluded() bool { return o.TaxInclusive }

type Order struct {
	ID              uuid.UUID
	CustomerID      *uuid.UUID
	Email           string
	ChannelID       uuid.UUID
	Number          string
	Status          string
	Stage           string // a plugin's stage key inside the status, empty for none
	HeldFrom        string // the status an on-hold order returns to
	PaymentStatus   string
	PaymentProvider string
	// The gateway's handle (a Stripe PaymentIntent id, say), set at authorize and used to capture, refund, void and correlate webhooks - empty until authorized
	PaymentReference  string
	BillingAddress    OrderAddress
	ShippingAddress   OrderAddress
	Lines             []OrderLine
	Events            []OrderEvent
	SubtotalAmount    int64
	ShippingAmount    int64
	DiscountAmount    int64
	TaxAmount         int64
	ShippingTaxAmount int64 // the part of TaxAmount charged on shipping
	Fees              []Fee // what plugins charged on top, each with its part of TaxAmount
	feesUnreadable    bool  // the stored fees didn't decode - see decodeFees
	TotalAmount       int64
	AnonID            string // the visitor id it was placed under - a guest order's later events reach the profile its placement did
	Locale            string // the storefront language it was placed in, so its emails can go out in it - empty when not known
	TaxInclusive      bool   // its prices held their tax, as its channel priced it at placement
	AssistedBy        string
	Shopper           *auth.Shopper // the visitor as they placed it, kept in metadata.tracking so an event sent after they change their mind still follows the consent they bought under - nil unless a shop placed it
	// TRANSIENT and never persisted - set on the placement response for a client-side 3DS step and consumed by the storefront immediately
	PaymentActionKind   string // "", "redirect" or "challenge" - what the client must do with PaymentActionSecret
	PaymentActionSecret string
	PaymentFailed       bool // the gateway refused or never answered the authorization, so the order is placed unpaid
	// The cents of TotalAmount covered by gift cards - it reduces what's owed to the provider, not TotalAmount, since tax is on the full price
	GiftCardAmount    int64
	StoreCreditAmount int64
	CurrencyCode      string
	CustomerNote      string
	PONumber          string
	BusinessIDs       []BusinessID // the buyer's company identifiers, empty on personal purchases
	CheckoutFields    []CheckoutFieldAnswer
	Seller            *Seller // the letterhead as it read at placement, nil on orders placed before it was kept
	// What plugins recorded at placement, by their own keys - core's tracking snapshot lives beside it, not in it
	Metadata map[string]string
	// Stamped at fulfillment, from admin args or an OrderFulfilling subscriber, and empty otherwise
	Carrier        string
	TrackingNumber string
	// The built-in carrier's method uuid that priced the order, its re-price key - nil for external carriers, and for free or promo shipping
	ShippingMethodID *uuid.UUID
	// Record the chosen carrier and method so a pre-fulfillment edit can re-price authoritatively - nil when shipping was free or promotional
	ShippingCarrierSlug *string
	ShippingMethodCode  *string
	// none (digital only), physical or mixed
	FulfillmentNeed string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// The cents owed to the provider - taxed total minus the gift-card and store-credit tenders
func (o Order) AmountDue() int64 {
	return o.TotalAmount - o.GiftCardAmount - o.StoreCreditAmount
}

type OrderAddress struct {
	FirstName   string
	LastName    string
	Company     *string
	Street1     string
	Street2     *string
	City        string
	State       *string
	PostalCode  string
	CountryCode string
	Phone       *string
}

// BusinessID is one company identifier as the order records it - the label travels with the value, so an invoice reads
// "USt-IdNr. DE123456789" even after the country's fields are edited
type BusinessID struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// CheckoutFieldAnswer is a plugin's checkout field as the shopper answered it, with the label and type they saw
type CheckoutFieldAnswer struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
	Type  string `json:"type,omitempty"` // empty on orders placed before it was kept, which read as text
}

type OrderAmounts struct {
	Subtotal, Shipping, Discount, Tax, ShippingTax, Total int64
	Fees                                                  []Fee
}

// One line item, prices in cents - a bundle line carries the bundle total with picks in Components, and simple lines leave it empty
type OrderLine struct {
	ID          uuid.UUID
	OrderID     uuid.UUID
	ProductName string
	ProductSku  string
	UnitPrice   int64
	Quantity    float64
	TotalPrice  int64
	// The unit COGS snapshot at placement - nil means unknown, i.e. no catalog cost at the time
	CostCents *int64
	// A promotion free gift granted by core.add_free_gift - zero-priced, stock reserved like any other line, and excluded from pro-rata refunds since nothing was paid for it
	IsGift bool
	// An admin's free-form charge from an offer - no catalog product, nothing reserved or shipped
	IsCustom bool
	// The tax class the admin gave a custom line - empty on catalog lines, which take their product's
	TaxClass string
	// The line's share of the order's discount and its own tax, as the order was priced - what a refund of it gives
	// back and a report counts. Tax is in the price where the shop's prices include it, and on top where they don't
	DiscountCents int64
	TaxCents      int64
	Position      int // the line's place on the order, so it reads in the order it was bought
	// Where the unit price came from (cart.PriceCatalog, cart.PriceAdmin), and for a set price who set it, why, and
	// the catalog price it replaced - nil where there was none
	PriceSource   string
	PriceSetBy    *uuid.UUID
	PriceRef      string // the hook behind a price a plugin or webhook set
	PriceReason   string
	ListUnitPrice *int64
	// Coupons and promotions left the line alone - an edit that spreads a discount again does too
	NoPromotions bool
	// The line was bought as an add-on to another - a protection plan with the item it covers. It reads under that
	// line, an edit removes and re-quantifies it with it, and it can be refunded on its own
	ParentLineID *uuid.UUID
	// The line is nothing to ship - a service, a protection plan, a download, a custom charge - as its product type
	// said when the order was placed. It doesn't hold the order back from fulfilled
	NoShipping bool
	Components []OrderLineComponent
	// What the line took stock from besides or instead of itself, per line unit, snapshotted at placement
	StockParts []OrderLineStockPart
	Options    []OrderLineOption
	CreatedAt  time.Time
}

type OrderLineStockPart struct {
	ProductID uuid.UUID
	Quantity  float64
	Source    string // cart.StockPartKit or cart.StockPartOption
}

// One custom-option pick snapshot copied from the cart at placement - PriceDelta is already folded into the line's UnitPrice
type OrderLineOption struct {
	ID              uuid.UUID
	OrderLineID     uuid.UUID
	ProductOptionID uuid.UUID
	OptionValueID   *uuid.UUID
	InputType       string
	OptionTitle     string
	ValueLabel      string
	TextValue       string
	PriceDelta      int64
	Quantity        float64
	SortOrder       int32
	FileURL         string
	CreatedAt       time.Time
}

// A bundle line, as against a kit line whose components are its recipe - only a bundle pick carries an option
func (l OrderLine) IsBundle() bool {
	return len(l.Components) > 0 && l.Components[0].BundleOptionID != uuid.Nil
}

// One picked component under a bundle line, or one item of a kit's recipe - Quantity is the total, already multiplied by the parent quantity, and the option and selection ids are snapshots rather than FKs, Nil on a kit item
type OrderLineComponent struct {
	ID                uuid.UUID
	OrderLineID       uuid.UUID
	BundleOptionID    uuid.UUID
	BundleSelectionID uuid.UUID
	Returnable        bool // whether it can come back on its own - always on a bundle, the kit's setting at sale on a kit
	ProductID         uuid.UUID
	ProductSku        string
	ProductName       string
	UnitPrice         int64
	Quantity          float64
	SortOrder         int32
	CreatedAt         time.Time
}

// One tax rule's contribution to an order - name and rate are snapshots, so any rule shape lands here without the
// schema knowing about it and the record survives the rule being edited or deleted
type TaxLine struct {
	ID          uuid.UUID
	RuleID      *uuid.UUID
	Name        string
	RateBPS     int32
	AmountCents int64
}

type OrderEvent struct {
	ID         uuid.UUID
	OrderID    uuid.UUID
	Type       string
	Message    string
	ActorEmail string
	CreatedAt  time.Time
}

// ListPageFilter scopes the admin orders page - empty ChannelIDs means every channel (superuser), matching the customers pager
type ListPageFilter struct {
	ChannelIDs      []uuid.UUID
	Search          string
	Statuses        []string
	PaymentStatuses []string
	Stages          []string
	Limit           int32
	Offset          int32
	SkipCount       bool // the total is left 0, for callers that never show it
	// Set by a plugin's list filter - RestrictIDs narrows to OnlyIDs, which may be empty when nothing matched
	OnlyIDs     []uuid.UUID
	RestrictIDs bool
}

type Repository interface {
	CreateOrder(ctx context.Context, o Order) (Order, error)
	// Takes the scope's count for the period on its own - never inside the placement transaction
	NextOrderNumber(ctx context.Context, scope, period string) (int64, error)
	OrderNumberTaken(ctx context.Context, number string) (bool, error)
	DefaultOrderNumber(ctx context.Context) (string, error)
	AddOrderLine(ctx context.Context, line OrderLine) (OrderLine, error)
	// Each named line's share of the discount and its tax, the three slices in step
	SetOrderLineMoney(ctx context.Context, orderID uuid.UUID, lineIDs []uuid.UUID, discounts, taxes []int64) error
	AddOrderLineComponent(ctx context.Context, component OrderLineComponent) (OrderLineComponent, error)
	AddOrderLineStockParts(ctx context.Context, orderLineID uuid.UUID, parts []OrderLineStockPart) error
	AddOrderLineOption(ctx context.Context, option OrderLineOption) (OrderLineOption, error)
	AddOrderEvent(ctx context.Context, event OrderEvent) (OrderEvent, error)
	GetOrderByID(ctx context.Context, id uuid.UUID) (Order, error)
	ListOrderLinesByOrder(ctx context.Context, orderID uuid.UUID) ([]OrderLine, error)
	ListOrderEventsByOrder(ctx context.Context, orderID uuid.UUID) ([]OrderEvent, error)
	ListOrdersPage(ctx context.Context, f ListPageFilter) ([]Order, int64, error)
	ListOrdersByCustomer(ctx context.Context, customerID uuid.UUID) ([]Order, error)
	GetGuestOrder(ctx context.Context, id uuid.UUID, email string) (Order, error)
	TrackOrderLookup(ctx context.Context, number, email, postalCode string) (TrackedOrder, error)
	// Attaches guest orders on channelID under email to customerID and returns the count, where zero is valid - so a new customer's first /account/orders visit shows pre-registration history
	ClaimGuestOrdersByEmail(ctx context.Context, customerID uuid.UUID, email string, channelID uuid.UUID) (int64, error)
	// fromStatus is the status the caller validated the transition against - no row matches when it already moved, so concurrent callers can't both commit
	UpdateOrderStatusFrom(ctx context.Context, id uuid.UUID, fromStatus, status string) (Order, error)
	UpdateOrderLineQuantity(ctx context.Context, lineID uuid.UUID, quantity float64, totalPrice int64) (OrderLine, error)
	SoftDeleteOrderLine(ctx context.Context, lineID uuid.UUID) (OrderLine, error)
	UpdateOrderAmounts(ctx context.Context, id uuid.UUID, a OrderAmounts) (Order, error)
	UpdateOrderAddresses(ctx context.Context, id uuid.UUID, billing, shipping OrderAddress) (Order, error)
	SetReturnExchangeOrder(ctx context.Context, returnID, orderID uuid.UUID) (OrderReturn, error)
	// Stamps carrier and tracking inside the fulfill tx, so status and tracking commit atomically
	UpdateOrderTracking(ctx context.Context, id uuid.UUID, carrier, trackingNumber string) (Order, error)
	SetStoreCreditTender(ctx context.Context, id uuid.UUID, storeCreditAmount int64, paymentStatus string) (Order, error)
	SetGiftCardTender(ctx context.Context, id uuid.UUID, giftCardAmount int64, paymentStatus string) (Order, error)
	SetPaymentState(ctx context.Context, id uuid.UUID, paymentStatus, paymentReference string) (Order, error)
	// SetPaymentState only while the status is still from - false when someone moved it first
	SetPaymentStateFrom(ctx context.Context, id uuid.UUID, from, paymentStatus, paymentReference string) (Order, bool, error)
	SetPaymentReference(ctx context.Context, id uuid.UUID, paymentReference string) (Order, error)
	// The payment-sync sweep's worklist - unpaid gateway orders holding a provider reference, bounded so ancient ones stop polling
	ListOrdersAwaitingPaymentSync(ctx context.Context, notBefore, olderThan time.Time, maxRows int32) ([]Order, error)
	// The unpaid-order sweep's worklist - one channel's unpaid, unshipped orders placed before the cutoff, oldest first
	ListStaleUnpaidOrders(ctx context.Context, channelID uuid.UUID, placedBefore time.Time, maxRows int32) ([]Order, error)

	// The payment ledger - a durable record of every authorize, capture, refund and void - It's the source of truth for amounts, and payment_status derives from the succeeded sums
	InsertPaymentTransaction(ctx context.Context, t PaymentTransaction) (PaymentTransaction, error)
	LockOrderForPayment(ctx context.Context, orderID uuid.UUID) error
	// The same row lock, for the paths that plan against the order's lines - shipping and editing
	LockOrder(ctx context.Context, orderID uuid.UUID) error
	PaymentTotalsActiveByKind(ctx context.Context, orderID uuid.UUID) (PaymentTotals, error)
	// Settles a pending row - false with the row as it stands when it was already final
	MarkPaymentTransaction(ctx context.Context, id uuid.UUID, status, providerReference string) (PaymentTransaction, bool, error)
	MarkCreditMemoFailed(ctx context.Context, id uuid.UUID) error
	ListPaymentTransactions(ctx context.Context, orderID uuid.UUID) ([]PaymentTransaction, error)
	PaymentTotalsByKind(ctx context.Context, orderID uuid.UUID) (PaymentTotals, error)
	FindPaymentTransactionByKey(ctx context.Context, idempotencyKey string) (PaymentTransaction, bool, error)

	// Partial-shipment records - ShippedByOrderLine sums non-cancelled shipped qty for the over-ship guard
	CreateFulfillment(ctx context.Context, f Fulfillment) (Fulfillment, error)
	AddFulfillmentLine(ctx context.Context, fulfillmentID uuid.UUID, line FulfillmentLine) (FulfillmentLine, error)
	ListFulfillments(ctx context.Context, orderID uuid.UUID) ([]Fulfillment, error)
	GetFulfillment(ctx context.Context, id uuid.UUID) (Fulfillment, error)
	ShippedByOrderLine(ctx context.Context, orderID uuid.UUID) (map[uuid.UUID]float64, error)
	CountFulfillments(ctx context.Context, orderID uuid.UUID) (int64, error)

	CreateShippingLabel(ctx context.Context, l ShippingLabel) (ShippingLabel, error)
	GetShippingLabel(ctx context.Context, id uuid.UUID) (ShippingLabel, error)

	// Returns / RMA, requested to approved to received to refunded, or rejected
	// ReturnedByOrderLine sums non-rejected returned qty for the "return <= shipped minus already-returned" guard
	CreateReturn(ctx context.Context, r OrderReturn) (OrderReturn, error)
	AddReturnLine(ctx context.Context, returnID uuid.UUID, line OrderReturnLine) (OrderReturnLine, error)
	GetReturn(ctx context.Context, id uuid.UUID) (OrderReturn, error)
	ListReturns(ctx context.Context, orderID uuid.UUID) ([]OrderReturn, error)
	// Moves a return from one status to another - RETURN_STATUS_RACED when it already left from
	UpdateReturnStatus(ctx context.Context, id uuid.UUID, from, status string) (OrderReturn, error)
	MarkReturnRefunded(ctx context.Context, id uuid.UUID, refundAmount int64, giftCardID *uuid.UUID) (OrderReturn, error)
	ReturnedByOrderLine(ctx context.Context, orderID uuid.UUID) (map[uuid.UUID]float64, error)
	ReturnedByComponent(ctx context.Context, orderID uuid.UUID) (map[uuid.UUID]float64, error)

	// Tax breakdown - replaced wholesale on an edit, since a recompute invalidates the old rows
	InsertTaxLine(ctx context.Context, orderID uuid.UUID, line TaxLine) error
	InsertShipment(ctx context.Context, orderID uuid.UUID, position int32, sh ShipmentInput, amount int64) error
	ListShipments(ctx context.Context, orderID uuid.UUID) ([]Shipment, error)
	CountShipments(ctx context.Context, orderID uuid.UUID) (int64, error)
	SetShipmentAmount(ctx context.Context, orderID uuid.UUID, amount int64) error
	SetShipmentLines(ctx context.Context, shipmentID uuid.UUID, lines []ShipmentLine) error
	SetShipmentShipTo(ctx context.Context, orderID uuid.UUID, shipTo OrderAddress) error
	SetFulfillmentNeed(ctx context.Context, orderID uuid.UUID, need string) error
	ListTaxLines(ctx context.Context, orderID uuid.UUID) ([]TaxLine, error)
	DeleteTaxLines(ctx context.Context, orderID uuid.UUID) error

	// CreditedByOrderLine sums credited qty across every memo, bounding a direct memo the way shipped-minus-returned bounds an RMA
	CreateCreditMemo(ctx context.Context, m CreditMemo) (CreditMemo, error)
	AddCreditMemoLine(ctx context.Context, memoID uuid.UUID, line CreditMemoLine) (CreditMemoLine, error)
	GetCreditMemo(ctx context.Context, id uuid.UUID) (CreditMemo, error)
	GetCreditMemoByReturn(ctx context.Context, returnID uuid.UUID) (CreditMemo, bool, error)
	ListCreditMemos(ctx context.Context, orderID uuid.UUID) ([]CreditMemo, error)
	CreditedByOrderLine(ctx context.Context, orderID uuid.UUID) (map[uuid.UUID]float64, error)
	LinkPaymentTransactionToMemo(ctx context.Context, txnID, memoID uuid.UUID) error

	// Lossless hold round-trip - releasing restores the status held from instead of always confirming
	HoldOrderFrom(ctx context.Context, orderID uuid.UUID, fromStatus string) (Order, error)
	SetOrderStage(ctx context.Context, orderID uuid.UUID, stage string) error
	SetOrderStageFrom(ctx context.Context, orderID uuid.UUID, fromStatus, fromStage, stage string) error
	ReleaseOrderToHeldFrom(ctx context.Context, orderID uuid.UUID) (Order, error)

	WithTx(tx *sql.Tx) Repository
}

const (
	FulfillmentPending   = "pending"
	FulfillmentShipped   = "shipped"
	FulfillmentCancelled = "cancelled"
)

// What a track-order lookup may reveal once number, email and postcode all matched - never the order itself
type TrackedOrder struct {
	ID         uuid.UUID
	ChannelID  uuid.UUID
	Email      string // as stored, so a guest hand-off can call GetGuestOrder with the exact value
	HasAccount bool
}

type Fulfillment struct {
	ID             uuid.UUID
	OrderID        uuid.UUID
	Status         string
	Carrier        string
	TrackingNumber string
	Sequence       int32
	// The declared insurance value, 0 for uninsured, passed to the carrier's label call
	InsuredValueCents int64
	ShippedAt         *time.Time
	Lines             []FulfillmentLine
	Labels            []ShippingLabel
	CreatedAt         time.Time
}

type ShippingLabel struct {
	ID             uuid.UUID
	FulfillmentID  uuid.UUID
	CarrierSlug    string
	Format         string // "pdf" / "png" / "zpl" / "txt"
	TrackingNumber string
	Doc            []byte
	CreatedAt      time.Time
}

type FulfillmentLine struct {
	ID            uuid.UUID
	FulfillmentID uuid.UUID
	OrderLineID   uuid.UUID
	Quantity      float64
}

const (
	PaymentTxnAuthorize = "authorize"
	PaymentTxnCapture   = "capture"
	PaymentTxnRefund    = "refund"
	PaymentTxnVoid      = "void"

	PaymentTxnPending   = "pending"
	PaymentTxnSucceeded = "succeeded"
	PaymentTxnFailed    = "failed"
)

type PaymentTransaction struct {
	ID                uuid.UUID
	OrderID           uuid.UUID
	Kind              string
	AmountCents       int64
	Status            string
	ProviderSlug      string
	ProviderReference string
	IdempotencyKey    string
	Reason            string
	// Links a refund row back to the return that issued it, nil for non-return actions
	ReturnID     *uuid.UUID
	CreditMemoID *uuid.UUID // every refund gets one, from an RMA or issued directly
	// Backdates the row on write, for money that landed before anyone recorded it - nil keeps NOW()
	OccurredAt *time.Time
	CreatedAt  time.Time
}

// The succeeded sums per kind - the basis for payment status and the over-capture and over-refund guards
type PaymentTotals struct {
	Authorized int64
	Captured   int64
	Refunded   int64
	Voided     int64
}

const (
	ReturnRequested = "requested"
	ReturnApproved  = "approved"
	ReturnRejected  = "rejected"
	ReturnReceived  = "received"
	ReturnRefunded  = "refunded"
)

const (
	RefundTargetOriginal = "original"
	RefundTargetGiftCard = "gift_card"
)

// An RMA - a request to send back shipped quantity, with optional restock and a refund to the original tender or a new gift card
type OrderReturn struct {
	ID                uuid.UUID
	OrderID           uuid.UUID
	RMANumber         string
	Status            string
	Reason            string
	Restock           bool
	RefundTarget      string
	RefundAmountCents int64
	// "refund" (the default) issues money after receipt, "exchange" opens a zero-priced replacement draft
	Resolution       string
	ExchangeOrderID  *uuid.UUID
	IssuedGiftCardID *uuid.UUID
	AdminID          *uuid.UUID
	Lines            []OrderReturnLine
	CreditMemoNumber string // set once the refund is issued
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// One line and quantity in a return - RefundUnitCents snapshots the discounted per-unit basis at request time, so the refund survives later order edits
type OrderReturnLine struct {
	ID              uuid.UUID
	ReturnID        uuid.UUID
	OrderLineID     uuid.UUID
	Quantity        float64
	Reason          string
	RefundUnitCents int64
	// Set when the line returns one component of a bundle line - Quantity then counts that component's units
	ComponentID *uuid.UUID
}

// ErrOrderNumberTaken is an insert whose number another order took first
var ErrOrderNumberTaken = errors.New("order number already taken")

// Seller is what an order's documents say as of its placement: who sold it, each document kind's closing text, and the
// note set on the buyer's country for a business purchase
type Seller struct {
	Name    string            `json:"name"`
	Lines   []string          `json:"lines"`
	Footers map[string]string `json:"footers,omitempty"`
	Note    string            `json:"note,omitempty"`
}
