package wiring

import "time"

// What a query or a mutation gets on each surface when the environment says nothing. A storefront page waits on the answer, so its limit is the shorter; an admin's report or bulk edit is allowed a minute
const (
	DefaultFrontRequestTimeout = 20 * time.Second
	DefaultAdminRequestTimeout = 60 * time.Second
)

// A field that waits on something slower than its surface allows has a deadline of its own, and an operation that selects one runs under it (graphqlx.Deadline).
// deadlines_test.go fails when a name here is no longer a field of its schema.

// The AI provider is given 120 seconds a call by ai.Service's client, and signalsChat bounds its own turn at 90
const aiFieldDeadline = 150 * time.Second

var adminFieldDeadlines = map[string]time.Duration{
	"generateCMSPageSeo":           aiFieldDeadline,
	"generateMediaAltText":         aiFieldDeadline,
	"translateCMSPage":             aiFieldDeadline,
	"suggestEmailSubjects":         aiFieldDeadline,
	"generateProductReviewSummary": aiFieldDeadline,
	"aiInsights":                   aiFieldDeadline,
	"signalsChat":                  aiFieldDeadline,
	"runChatAction":                aiFieldDeadline,
}

// A payment gateway or a remote provider may be given up to 30 seconds for one call by its own setting, and checkout asks several in a row
const checkoutFieldDeadline = 60 * time.Second

// The storefront mutations that reach payment.Service, and the checkout steps - every one of which goes through checkoutWrite, where a carrier is quoted and a remote validator asked.
// A read or a cart edit that reaches a remote provider keeps the surface's deadline: a provider answers within 5 seconds unless its own timeout was raised
var frontFieldDeadlines = map[string]time.Duration{
	// the gateway: authorise, confirm, vault and forget a card
	"placeOrder":            checkoutFieldDeadline,
	"finalizeOrderPayment":  checkoutFieldDeadline,
	"savePaymentMethod":     checkoutFieldDeadline,
	"deleteMyPaymentMethod": checkoutFieldDeadline,
	// the checkout steps
	"setCartDestination":    checkoutFieldDeadline,
	"setCartShippingMethod": checkoutFieldDeadline,
	"setCartSplitDelivery":  checkoutFieldDeadline,
	"setCartDelivery":       checkoutFieldDeadline,
	"setCartDeliveryPoint":  checkoutFieldDeadline,
	"setCartDetails":        checkoutFieldDeadline,
	"setCartPaymentMethod":  checkoutFieldDeadline,
	"applyGiftCard":         checkoutFieldDeadline,
	"removeGiftCard":        checkoutFieldDeadline,
	"setCartStoreCredit":    checkoutFieldDeadline,
}
