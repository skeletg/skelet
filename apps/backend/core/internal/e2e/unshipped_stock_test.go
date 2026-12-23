package e2e

import (
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/internal/inventory"
	"github.com/skeletg/skelet/apps/backend/core/internal/order"
)

// Scenario: a jacket and two seats on a fitting session - counted stock, nothing to ship. Shipping the jacket fulfils
// the order, and the seats' hold is consumed with it. The hold used to stay on the fulfilled order for good: two
// seats nobody could buy, and two still counted as on hand
func TestStockThatDoesNotShipIsConsumedWhenTheOrderIsFulfilled(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 20, 10_000)

	suffix := uuid.NewString()[:8]
	pt, err := h.D.Catalog.CreateProductType(h.Ctx, catalog.CreateProductTypeInput{
		Slug: "e2e-seat-" + suffix, Name: "Seat " + suffix, IsShippingRequired: false, TracksInventory: true,
	})
	if err != nil {
		t.Fatalf("product type: %v", err)
	}
	price := int64(2_500)
	seat, err := h.D.Catalog.CreateProduct(h.Ctx, catalog.CreateProductInput{
		ProductTypeID: pt.ID, Locale: "en", Name: "Seat " + suffix, SKU: "e2e-seat-sku-" + suffix, DefaultCurrencyCode: "USD", DefaultPrice: price,
	})
	if err != nil {
		t.Fatalf("product: %v", err)
	}
	if _, err := h.D.Catalog.SetProductListing(h.Ctx, catalog.ProductChannelListingInput{ProductID: seat.ID, ChannelID: f.Channel.ID, Price: &price, IsPublished: true}); err != nil {
		t.Fatalf("listing: %v", err)
	}
	item, err := h.D.Inventory.EnsureItem(h.Ctx, seat.ID, true)
	if err != nil {
		t.Fatalf("item: %v", err)
	}
	if _, err := h.D.Inventory.AdjustLevel(h.Ctx, inventory.AdjustLevelInput{InventoryItemID: item.ID, LocationID: f.Location.ID, NewQuantity: 10}); err != nil {
		t.Fatalf("stock: %v", err)
	}
	seats := func() (onHand, reserved float64) {
		t.Helper()
		levels, err := h.D.Queries.ListInventoryLevelsByItem(h.Ctx, item.ID)
		if err != nil {
			t.Fatalf("levels: %v", err)
		}
		for _, l := range levels {
			onHand += l.Quantity
			reserved += l.ReservedQuantity
		}
		return onHand, reserved
	}

	c, err := h.D.Cart.CreateGuestCart(h.Ctx, f.Channel.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.D.Cart.AddToCart(h.Ctx, c.ID, nil, f.Product.SKU, 1); err != nil {
		t.Fatalf("add the jacket: %v", err)
	}
	if _, err := h.D.Cart.AddToCart(h.Ctx, c.ID, nil, seat.SKU, 2); err != nil {
		t.Fatalf("add the seats: %v", err)
	}
	o, err := h.TryPlace(t, f.Channel, c.ID)
	if err != nil {
		t.Fatalf("place: %v", err)
	}
	h.Settle(t)
	if onHand, reserved := seats(); onHand != 10 || reserved != 2 {
		t.Fatalf("after placement: %v seats on hand, %v reserved - want 10 and 2", onHand, reserved)
	}

	var jacketLine uuid.UUID
	for _, l := range h.OrderLines(t, o.ID) {
		if l.ProductSku == f.Product.SKU {
			jacketLine = l.ID
		}
	}
	for _, status := range []string{"confirmed", "processing"} {
		if _, err := h.D.Order.UpdateStatus(h.Ctx, o.ID, status); err != nil {
			t.Fatalf("advance to %s: %v", status, err)
		}
	}
	shipped, err := h.D.Order.CreateFulfillment(h.Ctx, order.CreateFulfillmentInput{
		OrderID: o.ID, Lines: []order.FulfillmentLineInput{{OrderLineID: jacketLine, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("ship the jacket: %v", err)
	}
	if shipped.Status != order.OrderStatusFulfilled {
		t.Fatalf("after shipping the jacket the order is %q, want fulfilled", shipped.Status)
	}
	h.Settle(t)

	if onHand, reserved := seats(); onHand != 8 || reserved != 0 {
		t.Errorf("after the order is fulfilled: %v seats on hand, %v reserved - want 8 and 0", onHand, reserved)
	}
	if reserved := h.ReservedFor(t, f); reserved != 0 {
		t.Errorf("the jacket still has %v reserved", reserved)
	}

	// The event replayed consumes nothing more
	h.RearmOutbox(t, order.EventFulfillmentCreated, o.ID.String(), 1)
	h.Settle(t)
	if onHand, reserved := seats(); onHand != 8 || reserved != 0 {
		t.Errorf("after a replay: %v seats on hand, %v reserved - want 8 and 0", onHand, reserved)
	}
}
