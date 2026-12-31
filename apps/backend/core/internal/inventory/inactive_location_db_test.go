package inventory

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/events"
)

// "Inactive" has to mean the same thing to the storefront, to placement and to an edit: the location's stock is there, and none of it is sold. It used to mean nothing outside pickup and the store finder

func setLocationActive(t *testing.T, conn *sql.DB, locID uuid.UUID, active bool) {
	t.Helper()
	if _, err := conn.Exec(`UPDATE inventory_locations SET is_active = $2 WHERE id = $1`, locID, active); err != nil {
		t.Fatalf("set location active=%v: %v", active, err)
	}
}

func TestAnInactiveLocationSellsNothingUntilItIsActiveAgain(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locA := seedLevel(t, conn, 3, 0)
	locB := seedSecondLocation(t, conn, itemID, 4)
	pid := productOf(t, conn, itemID)
	ch := someChannel(t, conn)
	attachLocation(t, conn, ch, locA, 0)
	attachLocation(t, conn, ch, locB, 1)
	setLocationActive(t, conn, locA, false)
	s := reserveSvc(t, conn, nil)
	ctx := context.Background()

	if got, err := s.Salable(ctx, pid, ch); err != nil || got != 4 {
		t.Fatalf("Salable = %v, %v, want the active location's 4", got, err)
	}
	first := seedOrder(t, conn, ch)
	res, err := s.Reserve(ctx, ch, first, []ReserveLine{
		{ProductID: pid, OrderLineID: seedOrderLine(t, conn, first, 4), Quantity: 4},
	})
	if err != nil {
		t.Fatalf("Reserve of the active location's 4: %v", err)
	}
	for _, a := range res.Allocations {
		if a.LocationID == locA {
			t.Errorf("allocated %v at the inactive location, though it is the channel's first", a.Quantity)
		}
	}
	if got := readReserved(t, conn, itemID, locA); got != 0 {
		t.Errorf("inactive location reserved = %v, want 0", got)
	}
	// the 3 on the inactive location's shelf don't cover it
	second := seedOrder(t, conn, ch)
	if _, err := s.Reserve(ctx, ch, second, []ReserveLine{
		{ProductID: pid, OrderLineID: seedOrderLine(t, conn, second, 1), Quantity: 1},
	}); !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("Reserve with stock only at the inactive location = %v, want ErrInsufficientStock", err)
	}

	setLocationActive(t, conn, locA, true)
	if got, err := s.Salable(ctx, pid, ch); err != nil || got != 3 {
		t.Fatalf("Salable once active again = %v, %v, want its 3", got, err)
	}
	if _, err := s.Reserve(ctx, ch, second, []ReserveLine{
		{ProductID: pid, OrderLineID: seedOrderLine(t, conn, second, 3), Quantity: 3},
	}); err != nil {
		t.Fatalf("Reserve once active again: %v", err)
	}
	if got := readReserved(t, conn, itemID, locA); got != 3 {
		t.Errorf("reactivated location reserved = %v, want 3", got)
	}
}

// A channel whose locations are all switched off is set up and has nothing to sell, which is a shortage - not the "no locations yet" of a store mid-setup, which stays ungated
func TestAChannelWithOnlyInactiveLocationsRefusesATrackedLine(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locID := seedLevel(t, conn, 10, 0)
	pid := productOf(t, conn, itemID)
	ch := someChannel(t, conn)
	attachLocation(t, conn, ch, locID, 0)
	setLocationActive(t, conn, locID, false)
	s := reserveSvc(t, conn, nil)
	orderID := seedOrder(t, conn, ch)

	_, err := s.Reserve(context.Background(), ch, orderID, []ReserveLine{
		{ProductID: pid, OrderLineID: seedOrderLine(t, conn, orderID, 1), Quantity: 1},
	})
	if !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("Reserve on a channel with only an inactive location = %v, want ErrInsufficientStock", err)
	}
	if n, _ := reservationRows(t, conn, orderID); n != 0 {
		t.Errorf("%d reservation rows written for a refused order", n)
	}
}

func TestABackorderIsParkedAtTheFirstLocationThatSells(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locA := seedLevel(t, conn, 1, 0)
	if _, err := conn.Exec(`UPDATE inventory_items SET backorderable = true WHERE id = $1`, itemID); err != nil {
		t.Fatalf("mark backorderable: %v", err)
	}
	locB := seedSecondLocation(t, conn, itemID, 1)
	pid := productOf(t, conn, itemID)
	ch := someChannel(t, conn)
	attachLocation(t, conn, ch, locA, 0)
	attachLocation(t, conn, ch, locB, 1)
	setLocationActive(t, conn, locA, false)
	s := reserveSvc(t, conn, nil)
	ctx := context.Background()

	first := seedOrder(t, conn, ch)
	if _, err := s.Reserve(ctx, ch, first, []ReserveLine{
		{ProductID: pid, OrderLineID: seedOrderLine(t, conn, first, 3), Quantity: 3},
	}); err != nil {
		t.Fatalf("Reserve of a backorderable shortage: %v", err)
	}
	if got := readReserved(t, conn, itemID, locA); got != 0 {
		t.Errorf("inactive first location reserved = %v, want nothing parked there", got)
	}
	if got := readReserved(t, conn, itemID, locB); got != 3 {
		t.Errorf("first selling location reserved = %v, want its 1 plus the 2 backordered", got)
	}

	// with nowhere selling, the hold is still written - at the channel's first location
	setLocationActive(t, conn, locB, false)
	second := seedOrder(t, conn, ch)
	if _, err := s.Reserve(ctx, ch, second, []ReserveLine{
		{ProductID: pid, OrderLineID: seedOrderLine(t, conn, second, 2), Quantity: 2},
	}); err != nil {
		t.Fatalf("Reserve of a backorder with no location active: %v", err)
	}
	if got := readReserved(t, conn, itemID, locA); got != 2 {
		t.Errorf("first assigned location reserved = %v, want the 2 backordered", got)
	}
}

// A routing subscriber picks the location, and one it may not pick is its bug - refused like a location the channel doesn't have
func TestARoutingOverrideToAnInactiveLocationIsRefused(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locA := seedLevel(t, conn, 5, 0)
	locB := seedSecondLocation(t, conn, itemID, 5)
	pid := productOf(t, conn, itemID)
	ch := someChannel(t, conn)
	attachLocation(t, conn, ch, locA, 0)
	attachLocation(t, conn, ch, locB, 1)
	setLocationActive(t, conn, locB, false)
	s := reserveSvc(t, conn, nil)
	orderID := seedOrder(t, conn, ch)
	lineID := seedOrderLine(t, conn, orderID, 1)

	bus := events.NewBus()
	bus.SubscribeSync(EventAllocating, 100, func(_ context.Context, e events.Event) error {
		*e.(*Allocating).Routing = map[uuid.UUID]uuid.UUID{lineID: locB}
		return nil
	})
	s.SetEventBus(bus)

	_, err := s.Reserve(context.Background(), ch, orderID, []ReserveLine{{ProductID: pid, OrderLineID: lineID, Quantity: 1}})
	if err == nil || errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("Reserve routed to an inactive location = %v, want the routing refused", err)
	}
	if n, _ := reservationRows(t, conn, orderID); n != 0 {
		t.Errorf("%d reservation rows written for a refused routing", n)
	}
}

// Deactivating stops new sales, not the orders already promised from that shelf
func TestAHoldPlacedBeforeDeactivationStillShips(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locID := seedLevel(t, conn, 5, 0)
	pid := productOf(t, conn, itemID)
	ch := someChannel(t, conn)
	attachLocation(t, conn, ch, locID, 0)
	s := reserveSvc(t, conn, nil)
	ctx := context.Background()
	orderID := seedOrder(t, conn, ch)
	lineID := seedOrderLine(t, conn, orderID, 2)
	if _, err := s.Reserve(ctx, ch, orderID, []ReserveLine{{ProductID: pid, OrderLineID: lineID, Quantity: 2}}); err != nil {
		t.Fatalf("Reserve: %v", err)
	}

	setLocationActive(t, conn, locID, false)
	if err := s.FulfillLines(ctx, orderID, []FulfillLineQty{{OrderLineID: lineID, Quantity: 2}}); err != nil {
		t.Fatalf("FulfillLines from a since-deactivated location: %v", err)
	}
	if got := readLevelQty(t, conn, itemID, locID); got != 3 {
		t.Errorf("on hand = %v, want the 2 shipped off the 5", got)
	}
	if got := readReserved(t, conn, itemID, locID); got != 0 {
		t.Errorf("reserved = %v, want the hold consumed", got)
	}
}
