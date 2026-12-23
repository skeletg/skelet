// Package cart is shopping-cart logic - customer-owned and guest carts, plus the merge when a customer logs in holding a guest cart
package cart

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/internal/delivery"
	"github.com/skeletg/skelet/apps/backend/core/internal/pricing"

	"github.com/google/uuid"
)

var ErrCartAlreadyConverted = errors.New("cart already converted")

// Deliberately one sentinel for "no such cart" and "not yours" - telling them apart lets anyone enumerate cart UUIDs
var ErrCartForbidden = errors.New("cart not found or not accessible")

var ErrCartNotActive = errors.New("cart is no longer active")

var ErrCartLineNotFound = errors.New("cart line not found")

var ErrCartNotFound = errors.New("cart not found") // admin console only - the storefront answers ErrCartForbidden for both

var ErrQuantityInvalid = errors.New("quantity must be a positive number")

var ErrSavedItemNotFound = errors.New("saved item not found")

var ErrLineNotSaveable = errors.New("bundle and configured items can't be saved for later yet")

var ErrDuplicateOntoSource = errors.New("a cart can't be duplicated onto itself")

var ErrCartEmailInvalid = errors.New("a valid email is required")

var ErrCartNoteTooLong = errors.New("the note is too long")

var ErrCartStoreMismatch = errors.New("cart store mismatch")

// The checkout kept changing while a step was saving - another tab or a double submit won every retry
var ErrCheckoutConflict = errors.New("the checkout changed while this step was saving - reload and try again")

var ErrQuantityOutOfBounds = errors.New("quantity outside the allowed range for this product")

var ErrProductNotPurchasable = errors.New("this product kind cannot be added to a cart directly") // simple, kit, gift-card and subscription can be direct lines - bundles go through AddBundleToCart with their selections, configurables resolve to a child SKU first

var ErrProductNotBundle = errors.New("AddBundleToCart requires a product of kind 'bundle'")

var ErrProductNotPublished = errors.New("product is not published on this store")

var ErrBundleSelectionMissing = errors.New("bundle requires a selection for a required option")

// A configurable selection was picked without one of its own variants
var ErrBundleVariantMissing = errors.New("bundle selection needs one of its variants picked")
var ErrBundleChanged = errors.New("bundle changed since it was added to the cart") // checkout's answer when stored picks no longer fit the live bundle - one code for the shopper, the specific rule only in the message

var ErrBundleSelectionInvalid = errors.New("bundle selection does not belong to this bundle")

var ErrBundleSelectionCardinality = errors.New("bundle option does not allow this many selections")

var ErrBundleOptionUnknown = errors.New("bundle option does not belong to this bundle")

var (
	ErrProductOptionUnknown     = errors.New("product option does not belong to this product")
	ErrProductOptionMissing     = errors.New("a required product option was not provided")
	ErrProductOptionsRequired   = errors.New("this product requires options - configure it on the product page")
	ErrLineConfigured           = errors.New("this item is in your cart with a configuration - adjust its quantity from the cart") // a plain add colliding with an existing configured line for the same SKU
	ErrProductOptionInvalid     = errors.New("invalid product option selection")
	ErrProductOptionHidden      = errors.New("product option is not available with the current selections") // loud by design - dropping it silently would desync the client's price from the server's
	ErrProductOptionQtyConflict = errors.New("selected options force conflicting quantities")               // two picked values force DIFFERENT line quantities
	ErrProductOptionQtyForced   = errors.New("quantity is set by the selected product options")
	ErrOptionValueUnavailable   = errors.New("this option choice is not sold on this channel")
	ErrOptionPriceUnavailable   = errors.New("this option choice has no surcharge set in this channel's currency")
	ErrProductOptionCardinality = errors.New("product option does not allow this many values")
	ErrOptionsUnsupportedKind   = errors.New("product kind does not support custom options") // sentinel the catalog adapter returns for kinds that never carry options (bundle, grouped, ...) - gates treat it as "no options" while any OTHER resolve error fails closed instead of skipping enforcement
)

// Enough catalog contract to enforce the kind invariant on add and materialize bundle structure - declared here so cart doesn't import catalog
type ProductResolver interface {
	ResolveSimplePricing(ctx context.Context, channelID uuid.UUID, sku string, customerID *uuid.UUID) (SimplePricing, error)             // canonical name and price, so the cart ignores client-supplied pricing - errors when the SKU has no listing or can't be a direct line
	ResolveBundleBySKU(ctx context.Context, channelID uuid.UUID, sku string) (BundleSnapshot, error)                                     // errors with ErrProductNotPublished unless the bundle is published on the channel
	ResolveProductOptions(ctx context.Context, channelID uuid.UUID, sku string, customerID *uuid.UUID) (ProductOptionsResolution, error) // customerID scopes pricing to B2B contract prices and customer-group tiers - nil for guests
}

type FileAssetResolver interface { // resolving also confirms the upload actually landed, and that it was uploaded for this product
	ResolveFileAsset(ctx context.Context, productID, id uuid.UUID) (FileAsset, error)
}

// Copied onto the line at add time so the client can't tamper with name or price
type SimplePricing struct {
	ProductName string
	UnitPrice   int64
	MinQty      *float64
	MaxQty      *float64
	QtyStep     float64
	CostCents   int64
	Tiers       []pricing.Tier // already scope-filtered by channel and customer group - the cart applies the lowest tier the line quantity reaches
}

type BundleSnapshot struct { // typed strings and ints so the cart doesn't import catalog domain types
	ProductID   uuid.UUID
	ProductName string
	Options     []BundleOptionSnapshot
	// The channel's pricing mode for the bundle - "sum", "fixed" or "sum_minus_percent", empty reads as sum
	Pricing         string
	DiscountPercent int16 // whole percent, read by sum_minus_percent
	FixedPrice      int64 // the bundle listing's effective price, read by fixed
}

// The bundle's unit price from its picks' sum under the channel's pricing mode - the percent comes off the whole, rounded half up to the minor unit
func (b BundleSnapshot) UnitPrice(sum int64) int64 {
	switch b.Pricing {
	case "fixed":
		return b.FixedPrice
	case "sum_minus_percent":
		return sum - (sum*int64(b.DiscountPercent)+50)/100
	}
	return sum
}

type BundleOptionSnapshot struct {
	ID            uuid.UUID
	InputType     string // "radio" | "dropdown" | "checkbox" | "multiselect"
	IsRequired    bool
	MinSelections int32
	MaxSelections *int32
	Selections    []BundleSelectionSnapshot
}

type BundleSelectionSnapshot struct {
	ID                uuid.UUID
	ProductID         uuid.UUID
	ProductSKU        string
	ProductName       string
	UnitPrice         int64
	QuantityPerBundle float64
	IsDefault         bool
	// Set when the selection is a configurable - the customer picks one of these at add-to-cart, and that variant is
	// what the component row holds, prices and reserves
	Variants         []BundleVariantSnapshot
	DiscountPercent  int16 // whole percent off the component's store price
	CustomerQuantity bool  // the customer may set QuantityPerBundle themselves
}

type BundleVariantSnapshot struct {
	ProductID   uuid.UUID
	ProductSKU  string
	ProductName string
	UnitPrice   int64
}

// CustomerID is nil for guests - every cart belongs to one store, and a customer holds one active shopper cart per store, plus any number of offers
type Cart struct {
	ID         uuid.UUID
	CustomerID *uuid.UUID
	ChannelID  uuid.UUID
	Status     string
	Kind       string // KindShopper or KindOffer
	Source     string // SourceWeb or SourceAgent
	AssistedBy string
	AssistedAt *time.Time
	// The AI trace of the assistant turn that last changed the cart - empty when tracing is off or an agent helped
	AssistTrace string
	Offer       *Offer // set on an offer only
	Handoff     *Handoff
	Email       string // a guest offer's recipient
	Note        string
	Checkout    Checkout
	// Moves on every checkout write, so a step computed from an earlier read can tell the row changed under it
	CheckoutVersion int64
	Lines           []CartLine
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Checkout is what the shopper has chosen so far, saved step by step so a reload resumes where they were - the cart stores it as given, and the resolvers validate each step before it lands here. Placement re-prices and re-validates all of it
type Checkout struct {
	ShippingAddress       *Address
	ShippingAddressID     *uuid.UUID // the saved address the snapshot came from, nil when typed in
	BillingSameAsShipping bool
	BillingAddress        *Address
	BillingAddressID      *uuid.UUID
	ShippingCarrierSlug   string // with ShippingMethodCode, empty when nothing is chosen
	ShippingMethodCode    string
	PaymentProviderSlug   string
	PONumber              string
	UseStoreCredit        bool
	GiftCardCodes         []string
	// Destination is where the order is headed before a full address exists - the first step quotes from it, and saving a shipping address overwrites it with that address's own
	Destination   Destination
	ContactPhone  string
	PurchaseType  string            // PurchasePersonal or PurchaseBusiness
	Company       string            // business purchases only, with BusinessIDs
	BusinessIDs   map[string]string // the company identifiers the country asks for, by field key ("ust_idnr" -> "DE123456789")
	PickupContact *PickupContact    // who collects a pickup order, nil until the details step of one
	// The answers to the plugins' checkout fields, by key - placement keeps those still asked
	Fields map[string]string
	// Deliveries holds the shopper's choice per delivery group, keyed by the group's key - a cart delivered as one uses delivery.CombinedGroupKey. Groups are recomputed from the lines on every read, so a selection whose group no longer exists is simply ignored
	Deliveries map[string]DeliverySelection
	// SplitDelivery is the shopper asking to choose per group when one option could cover every line
	SplitDelivery bool
}

// DeliverySelection is one group's delivery - the option and carrier method, and the point when the option's kind needs one. The point is a snapshot, re-checked at placement
type DeliverySelection struct {
	OptionID    uuid.UUID       `json:"optionId"`
	CarrierSlug string          `json:"carrierSlug,omitempty"`
	MethodCode  string          `json:"methodCode,omitempty"`
	Point       *delivery.Point `json:"point,omitempty"`
}

// Delivery is the group's selection - the zero value when nothing is chosen
func (c Checkout) Delivery(groupKey string) (DeliverySelection, bool) {
	d, ok := c.Deliveries[groupKey]
	return d, ok && d.OptionID != uuid.Nil
}

// SetDelivery stores a group's selection
func (c *Checkout) SetDelivery(groupKey string, d DeliverySelection) {
	if c.Deliveries == nil {
		c.Deliveries = map[string]DeliverySelection{}
	}
	c.Deliveries[groupKey] = d
}

const (
	PurchasePersonal = "personal"
	PurchaseBusiness = "business"
)

// Destination is the country, region and postcode shipping and tax are quoted for
type Destination struct {
	CountryCode string
	Region      string
	PostalCode  string
}

func (d Destination) IsZero() bool { return d.CountryCode == "" }

// PickupContact names who collects a pickup order - the shopper, or someone they send
type PickupContact struct {
	FirstName   string `json:"firstName"`
	LastName    string `json:"lastName"`
	SomeoneElse bool   `json:"someoneElse"`
}

// Address is a snapshot in the AddressInput shape - the storage format of the cart's address columns
type Address struct {
	FirstName   string  `json:"firstName"`
	LastName    string  `json:"lastName"`
	Company     *string `json:"company,omitempty"`
	Street1     string  `json:"street1"`
	Street2     *string `json:"street2,omitempty"`
	City        string  `json:"city"`
	State       *string `json:"state,omitempty"`
	PostalCode  string  `json:"postalCode"`
	CountryCode string  `json:"countryCode"`
	Phone       *string `json:"phone,omitempty"`
}

// EffectiveBilling is the billing address placement uses - the shipping snapshot when billing mirrors it
func (c Checkout) EffectiveBilling() (*Address, *uuid.UUID) {
	if c.BillingSameAsShipping {
		return c.ShippingAddress, c.ShippingAddressID
	}
	return c.BillingAddress, c.BillingAddressID
}

// QuoteDestination is what shipping and tax are quoted for - the shipping address once there is one, else the destination the first step saved
func (c Checkout) QuoteDestination() Destination {
	if c.ShippingAddress != nil {
		a := c.ShippingAddress
		d := Destination{CountryCode: a.CountryCode, PostalCode: a.PostalCode}
		if a.State != nil {
			d.Region = *a.State
		}
		return d
	}
	return c.Destination
}

// ShippingCountry is the destination's country, empty until the first step is saved
func (c Checkout) ShippingCountry() string {
	return c.QuoteDestination().CountryCode
}

// A BUNDLE line carries the bundle total with picks in Components, one row per component - simple lines leave it empty
type CartLine struct {
	ID          uuid.UUID
	CartID      uuid.UUID
	ProductName string
	ProductSku  string
	UnitPrice   int64
	Quantity    float64
	// Where the price came from: PriceCatalog, or who set it - a set price holds through repricing (PriceHeld)
	PriceSource   string
	PriceSetBy    *uuid.UUID // the admin behind a set price
	PriceRef      string     // the hook behind one: "plugin:<slug>" or "webhook:<name>"
	PriceReason   string
	ListUnitPrice *int64 // the catalog price a set price replaced - nil on a catalog line, and where there was none
	// A price set on a shopper's own cart is for at most this many and until this moment - nil on an offer's lines,
	// which the recipient can't change and the offer's own expiry covers
	PriceMaxQuantity *float64
	PriceExpiresAt   *time.Time
	// Coupons and promotions leave the line alone - the default once its price is set, and for whoever set it to lift.
	// The line still counts toward what the cart holds
	NoPromotions bool
	// The line belongs to another - an add-on picked as one of its options, sold as a line of its own. It goes when
	// its parent goes and holds PerParent of itself for each of the parent, so its quantity is never edited directly.
	// ParentValueID is the option choice on the parent it stands for
	ParentLineID  *uuid.UUID
	PerParent     *float64
	ParentValueID *uuid.UUID
	// A cart.bundle.adding hook set the bundle's price - checkout refreshes the components but keeps that price
	BundleHookPriced bool
	// Names a bundle line's picks, so one bundle can sit in the cart in several configurations - empty on every other line
	ConfigKey  string
	IsCustom   bool   // a free-form charge an admin added to an offer - no catalog product, never ships, nothing to reserve
	TaxClass   string // a custom line's own tax class, empty on catalog lines (they take their product's)
	IsGift     bool   // a promotion free gift - order placement appends these in memory after the engine runs, so they reach order_lines and the stock reservation without ever being a cart_lines row the shopper could edit
	Components []CartLineComponent
	// Set by order placement and edits, never stored on a cart: what the order takes stock from per line unit
	StockParts []CartLineStockPart `json:"-"`
	Options    []CartLineOption
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

const (
	StockPartKit    = "kit"    // a kit component - the kit line itself owns no stock
	StockPartOption = "option" // a picked value's linked source, taken on top of the line's own product
)

type CartLineStockPart struct {
	ProductID uuid.UUID
	Quantity  float64
	Source    string
}

// Whether the line's own product is reserved - a kit line takes only its components
func OwnsStock(parts []CartLineStockPart) bool {
	for _, p := range parts {
		if p.Source == StockPartKit {
			return false
		}
	}
	return true
}

// The products a bundle line's components take stock from, per line unit - the rows hold line totals, so divide back by the line quantity
func ComponentStockParts(l CartLine) []CartLineStockPart {
	if l.Quantity <= 0 {
		return nil
	}
	out := make([]CartLineStockPart, 0, len(l.Components))
	for _, c := range l.Components {
		out = append(out, CartLineStockPart{ProductID: c.ProductID, Quantity: c.Quantity / l.Quantity})
	}
	return out
}

// The linked sources a configured line's picks take stock from, per line unit
func OptionStockParts(opts []CartLineOption) []CartLineStockPart {
	var out []CartLineStockPart
	for _, o := range opts {
		if o.SourceProductID == nil || o.Quantity <= 0 {
			continue
		}
		out = append(out, CartLineStockPart{ProductID: *o.SourceProductID, Quantity: o.Quantity, Source: StockPartOption})
	}
	return out
}

type CartLineOptionInput struct { // ValueIDs for select-family options, TextValue for free-text, ISO-date and the file reference
	OptionID    uuid.UUID
	ValueIDs    []uuid.UUID
	TextValue   string
	FileAssetID *uuid.UUID // transient - the server resolves it to validate and snapshot the URL plus filename, the id itself isn't persisted
}

type CartLineOption struct { // PriceDelta is the cents added to the UNIT price, already multiplied by the value's quantity
	ID              uuid.UUID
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
	SourceProductID *uuid.UUID // snapshot of the value's linked source, so a later relink can't change what the line takes stock from
}

type AddConfiguredToCartInput struct { // re-adding the same SKU replaces the configuration rather than summing, like AddBundleToCartInput
	ProductSku string
	Quantity   float64
	Options    []CartLineOptionInput
}

// Quantity is the line's total (per-bundle quantity times the line quantity), read as-is at reservation - the option and selection ids are snapshots rather than FKs, so editing the bundle later can't break the line
type CartLineComponent struct {
	ID                uuid.UUID
	CartLineID        uuid.UUID
	BundleOptionID    uuid.UUID
	BundleSelectionID uuid.UUID
	ProductID         uuid.UUID
	ProductSku        string
	ProductName       string
	UnitPrice         int64
	Quantity          float64
	SortOrder         int32
	CreatedAt         time.Time
}

// Where a line's price can come from. A catalog line is priced again from the catalog whenever checkout reads the
// cart; every other source is a price someone set, which holds
const (
	PriceCatalog = "catalog"
	PriceAdmin   = "admin"
	// A plugin's handler or a sync webhook set it, answering cart.line.adding or cart.line.updating
	PriceHook = "hook"
)

// MaxPriceReason is how long the note on a set price may be
const MaxPriceReason = 200

// PriceHeld is whether the line's price was set rather than read from the catalog, and still stands - repricing
// leaves it alone. A set price past its expiry no longer holds: the next reprice puts the line back on the catalog's
func (l CartLine) PriceHeld() bool { return l.PriceHeldAt(time.Now()) }

func (l CartLine) PriceHeldAt(now time.Time) bool {
	return l.PriceSet() && (l.PriceExpiresAt == nil || now.Before(*l.PriceExpiresAt))
}

// PriceSet is whether someone set the line's price, lapsed or not
func (l CartLine) PriceSet() bool { return l.PriceSource != "" && l.PriceSource != PriceCatalog }

// PriceQuantityErr refuses a quantity past what the line's set price is for - the shopper's own limit, never an admin's
func (l CartLine) PriceQuantityErr(quantity float64) error {
	if l.PriceHeld() && l.PriceMaxQuantity != nil && quantity > *l.PriceMaxQuantity {
		return &PriceQuantityError{Max: *l.PriceMaxQuantity}
	}
	return nil
}

// LinePrice is a price put on a line, and what is kept about it
type LinePrice struct {
	UnitPrice     int64
	Source        string
	SetBy         *uuid.UUID
	Ref           string
	Reason        string
	ListUnitPrice *int64
	MaxQuantity   *float64
	ExpiresAt     *time.Time
	NoPromotions  bool
}

// linePrice is what a line keeps about its set price, to put on the line it is copied to
func (l CartLine) linePrice() LinePrice {
	return LinePrice{
		UnitPrice: l.UnitPrice, Source: l.PriceSource, SetBy: l.PriceSetBy, Ref: l.PriceRef, Reason: l.PriceReason, ListUnitPrice: l.ListUnitPrice,
		MaxQuantity: l.PriceMaxQuantity, ExpiresAt: l.PriceExpiresAt, NoPromotions: l.NoPromotions,
	}
}

type AddCartLineInput struct {
	ProductName string
	ProductSku  string
	UnitPrice   int64
	Quantity    float64
}

type AddBundleLineInput struct {
	ProductName string
	ProductSku  string
	UnitPrice   int64
	Quantity    float64
	Components  []AddCartLineComponentInput
	HookPriced  bool
	ConfigKey   string // the picks' key - a line rewritten in place passes the key it already has
	// Coupons and promotions leave the line alone - a hook priced it and didn't say they apply
	NoPromotions bool
	// Whether a price set on the line this replaces stays - true for everything but a shopper picking again
	KeepSetPrice bool
}

type AddConfiguredLineInput struct {
	ProductName string
	ProductSku  string
	UnitPrice   int64
	Quantity    float64
	Options     []CartLineOption
	// Whether a price set on the line this replaces stays - true for everything but a shopper picking again
	KeepSetPrice bool
	// The picks sold as lines of their own under this one - they replace whatever add-ons the line had
	AddOns []LineAddOn
}

// LineAddOn is an option choice sold as its source product's own line, under the line it was picked on
type LineAddOn struct {
	ValueID      uuid.UUID // the choice on the parent
	ProductID    uuid.UUID
	ProductSku   string
	ProductName  string
	UnitPrice    int64
	PerParent    float64 // how many of it go with each of the parent
	NoPromotions bool
}

type SavedItem struct { // parked off the cart via save-for-later - cart-scoped and guest-capable, simple lines only in v1
	ID          uuid.UUID
	CartID      uuid.UUID
	ProductSku  string
	ProductName string
	Quantity    float64
	CreatedAt   time.Time
}

type AddCartLineComponentInput struct {
	BundleOptionID    uuid.UUID
	BundleSelectionID uuid.UUID
	ProductID         uuid.UUID
	ProductSku        string
	ProductName       string
	UnitPrice         int64
	Quantity          float64
	SortOrder         int32
}

type Repository interface {
	GetCartByID(ctx context.Context, cartID uuid.UUID) (Cart, error)
	GetCartByCustomerAndChannel(ctx context.Context, customerID, channelID uuid.UUID) (Cart, error)
	CreateCart(ctx context.Context, customerID *uuid.UUID, channelID uuid.UUID) (Cart, error)
	ReassignCart(ctx context.Context, cartID, customerID uuid.UUID) (Cart, error)
	GetCartLineByID(ctx context.Context, lineID uuid.UUID) (CartLine, error)
	ListCartLinesByCart(ctx context.Context, cartID uuid.UUID) ([]CartLine, error)
	UpsertCartLineBySku(ctx context.Context, cartID uuid.UUID, input AddCartLineInput) (CartLine, error)            // SUMS an existing same-SKU line, and the incoming unit_price wins
	UpsertBundleCartLine(ctx context.Context, cartID uuid.UUID, input AddBundleLineInput) (CartLine, error)         // on conflict quantity and unit_price REPLACE - a fresh selection, not more of the old mix - and the components are replaced in place
	UpsertConfiguredCartLine(ctx context.Context, cartID uuid.UUID, input AddConfiguredLineInput) (CartLine, error) // REPLACES quantity and unit_price, and replaces the option rows in place
	UpdateCartLineQuantity(ctx context.Context, lineID uuid.UUID, quantity float64) (CartLine, error)
	UpdateCartLineQuantityPrice(ctx context.Context, lineID uuid.UUID, quantity float64, unitPrice int64) (CartLine, error)
	SetBundleLineQuantity(ctx context.Context, lineID uuid.UUID, quantity float64) error // rescales the component rows with the line
	RemoveCartLine(ctx context.Context, lineID uuid.UUID) error
	ClearCartLines(ctx context.Context, cartID uuid.UUID) error
	ConvertCart(ctx context.Context, cartID uuid.UUID) error
	SetCartMerged(ctx context.Context, cartID uuid.UUID) error
	SetCartOrder(ctx context.Context, cartID, orderID uuid.UUID) error

	CreateAgentCart(ctx context.Context, channelID uuid.UUID) (Cart, error)
	StartHandoff(ctx context.Context, cartID uuid.UUID, expiresAt time.Time) (Cart, error) // ErrCartNotActive when the cart isn't an active agent cart
	GetCartByHandoffToken(ctx context.Context, token string) (Cart, error)
	RecordHandoffRedemption(ctx context.Context, agentCartID, cartID uuid.UUID) (bool, error) // false when this cart already had the handoff
	CarryHandoffRedemptions(ctx context.Context, fromCartID, toCartID uuid.UUID) error
	MarkCartAssisted(ctx context.Context, cartID uuid.UUID, by, trace string) error
	CarryCartAssisted(ctx context.Context, fromCartID, toCartID uuid.UUID) error
	CarryAppliedCodes(ctx context.Context, fromCartID, toCartID uuid.UUID) error // a code the target already has keeps its row

	CreateOfferCart(ctx context.Context, in CreateOfferInput) (Cart, error)
	GetOfferByToken(ctx context.Context, token string) (Cart, error)
	SetOffer(ctx context.Context, cartID uuid.UUID, in OfferSettings) error
	MarkOfferSent(ctx context.Context, cartID uuid.UUID) error
	MarkOfferOpened(ctx context.Context, cartID uuid.UUID) (bool, error) // the first open only
	RevokeOffer(ctx context.Context, cartID uuid.UUID) error
	BumpOfferLink(ctx context.Context, cartID uuid.UUID) (int32, error)
	ListCustomerOffers(ctx context.Context, customerID, channelID uuid.UUID) ([]Cart, error)
	ListExpiredOffers(ctx context.Context, limit int32) ([]Cart, error)
	MarkOffersExpiredNotified(ctx context.Context, ids []uuid.UUID) ([]Cart, error)
	SetLinePrice(ctx context.Context, lineID uuid.UUID, p LinePrice) (CartLine, error)
	// The set price of a line is for at least the quantity the line holds now
	RaiseLinePriceCap(ctx context.Context, lineID uuid.UUID) error
	// A line holds no more than its set price is for
	CapLineQuantity(ctx context.Context, lineID uuid.UUID) error
	// Removes an add-on line and the pick it stood for on its parent
	RemoveAddOnLine(ctx context.Context, line CartLine) error
	// Replaces what the line's option rules added to it, and prices the line at unitPrice - its catalog price, which a line whose price was set keeps as its list price
	SetLineRuleRows(ctx context.Context, line CartLine, rows []CartLineOption, unitPrice int64) error
	InsertCustomLine(ctx context.Context, cartID uuid.UUID, in CustomLineInput) (CartLine, error)

	ListCarts(ctx context.Context, f CartFilter) ([]CartListItem, error)
	CountCarts(ctx context.Context, f CartFilter) (int32, error)

	ListAbandoned(ctx context.Context, channelID uuid.UUID, threshold, maxAge time.Time, limit int32) ([]AbandonedCart, error) // one channel's active non-empty carts last touched between maxAge and threshold, and not notified since
	MarkAbandonedNotified(ctx context.Context, ids []uuid.UUID) error

	SetEmail(ctx context.Context, cartID uuid.UUID, email string) error

	SetNote(ctx context.Context, cartID uuid.UUID, note string) error

	LockCart(ctx context.Context, cartID uuid.UUID) (Cart, error) // GetCartByID under FOR UPDATE, for a checkout read-modify-write inside a transaction
	SetCheckout(ctx context.Context, cartID uuid.UUID, c Checkout) error

	PruneStale(ctx context.Context, cutoff time.Time) (int64, error)

	SaveItem(ctx context.Context, cartID uuid.UUID, sku, name string, qty float64) (SavedItem, error)
	GetSavedItem(ctx context.Context, id uuid.UUID) (SavedItem, error)
	DeleteSavedItem(ctx context.Context, id, cartID uuid.UUID) (bool, error) // false when nothing was there to delete
	ListSavedItems(ctx context.Context, cartID uuid.UUID) ([]SavedItem, error)

	WithTx(tx *sql.Tx) Repository
}

type AbandonedCart struct { // exactly one of CustomerID / Email identifies the recipient - the flow engine prefers the customer
	ID           uuid.UUID
	ChannelID    uuid.UUID
	CustomerID   uuid.UUID // uuid.Nil for guest carts
	Email        string    // set for guest carts, may be empty for customer carts
	LastActivity time.Time // when the cart or a line was last touched - the abandonment episode, a cart touched and left again is a new one
	AssistedBy   string    // who filled it, when the assistant or a shopper's agent did
}

type CartFilter struct {
	ChannelID     uuid.UUID
	CustomerID    *uuid.UUID
	Status        *string
	Kind          *string
	UpdatedBefore *time.Time
	Search        *string
	Limit         int32
	Offset        int32
}

type CartListItem struct {
	ID                uuid.UUID
	CustomerID        *uuid.UUID
	ChannelID         uuid.UUID
	Status            string
	Kind              string
	Source            string
	Email             string // the cart's own email - a guest offer's recipient
	OfferExpiresAt    *time.Time
	OfferSentAt       *time.Time
	OfferOpenedAt     *time.Time
	OfferRevokedAt    *time.Time
	OrderID           *uuid.UUID
	CustomerEmail     *string
	CustomerFirstName *string
	CustomerLastName  *string
	ItemCount         int32
	Subtotal          int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// What an admin starts an offer with - a customer, or a guest email
type CreateOfferInput struct {
	ChannelID  uuid.UUID
	CustomerID *uuid.UUID
	Email      string
	ExpiresAt  time.Time
	CreatedBy  *uuid.UUID
}

// The offer settings an admin edits after creating it
type OfferSettings struct {
	ExpiresAt      time.Time
	Message        string
	ShowInAccount  bool
	Locks          []string
	PaymentMethods []string
}

// A free-form line on an offer - the admin names and prices it, and nothing about it comes from the catalog
type CustomLineInput struct {
	Name      string
	UnitPrice int64
	Quantity  float64
	TaxClass  string
	By        *uuid.UUID // the admin adding it
	// Whether coupons and promotions may lower it - not unless the admin says so, like any price set by hand
	PromotionsApply bool
}

// AssistedCreditWindow is how long an assistant's or agent's help counts toward the order a cart becomes - long enough for a
// considered purchase, short enough that a cart left for weeks and filled again by hand isn't the helper's sale
const AssistedCreditWindow = 30 * 24 * time.Hour

// AssistedCredit is who helped fill the cart, while that help is recent enough to count for its order
func (c Cart) AssistedCredit(now time.Time) string {
	if c.AssistedBy == "" || c.AssistedAt == nil || now.Sub(*c.AssistedAt) > AssistedCreditWindow {
		return ""
	}
	return c.AssistedBy
}
