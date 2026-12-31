package inventory

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// Two transactions that each hold a stock row the other is waiting for are a deadlock, and Postgres ends one after a second with an error nothing classifies - the shopper read "internal error" for a cart that was in stock. Orders took their rows in cart-line and channel-priority order, a cancel or a shipment in map order; these run the pairs that collided, at the same moment, many times over

type togetherOrder struct {
	channel  uuid.UUID
	products []uuid.UUID // one line each, reserved in this order
	quantity float64
}

// placeTogether seeds one order per entry and reserves them all at the same moment
func placeTogether(t *testing.T, s *Service, conn *sql.DB, orders ...togetherOrder) (ids []uuid.UUID, errs []error) {
	t.Helper()
	ids = make([]uuid.UUID, len(orders))
	lines := make([][]ReserveLine, len(orders))
	for i, o := range orders {
		ids[i] = seedOrder(t, conn, o.channel)
		for _, pid := range o.products {
			lines[i] = append(lines[i], ReserveLine{ProductID: pid, OrderLineID: seedOrderLine(t, conn, ids[i], o.quantity), Quantity: o.quantity})
		}
	}
	errs = make([]error, len(orders))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range orders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = s.Reserve(context.Background(), orders[i].channel, ids[i], lines[i])
		}()
	}
	close(start)
	wg.Wait()
	return ids, errs
}

// Two products, each on its own shelf of one channel, with stock to spare
func twoProductsOneChannel(t *testing.T, conn *sql.DB) (ch, pidA, pidB, itemA, itemB uuid.UUID) {
	t.Helper()
	itemA, locA := seedLevel(t, conn, 100000, 0)
	itemB, locB := seedLevel(t, conn, 100000, 0)
	ch = someChannel(t, conn)
	attachLocation(t, conn, ch, locA, 0)
	attachLocation(t, conn, ch, locB, 1)
	return ch, productOf(t, conn, itemA), productOf(t, conn, itemB), itemA, itemB
}

func TestOrdersPlacedTogetherWithTheirLinesInOppositeOrderBothGoThrough(t *testing.T) {
	conn := recomputeDB(t)
	ch, pidA, pidB, _, _ := twoProductsOneChannel(t, conn)
	s := reserveSvc(t, conn, nil)

	for round := range 80 {
		_, errs := placeTogether(t, s, conn,
			togetherOrder{ch, []uuid.UUID{pidA, pidB}, 1},
			togetherOrder{ch, []uuid.UUID{pidB, pidA}, 1},
		)
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, order %d: %v", round, i, err)
			}
		}
	}
}

func TestOrdersPlacedTogetherInFlatModeBothGoThrough(t *testing.T) {
	conn := recomputeDB(t)
	ch, pidA, pidB, itemA, itemB := twoProductsOneChannel(t, conn)
	if _, err := conn.Exec(`UPDATE inventory_items SET quantity = 100000 WHERE id = ANY($1)`, []uuid.UUID{itemA, itemB}); err != nil {
		t.Fatalf("stock the flat quantities: %v", err)
	}
	s := reserveSvc(t, conn, nil)
	s.SetFlatModeToggle(stubFlatMode{on: true})

	for round := range 80 {
		_, errs := placeTogether(t, s, conn,
			togetherOrder{ch, []uuid.UUID{pidA, pidB}, 1},
			togetherOrder{ch, []uuid.UUID{pidB, pidA}, 1},
		)
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, order %d: %v", round, i, err)
			}
		}
	}
}

// Two channels that draw the same two locations down in opposite order invert the locks on a single product, as soon as a line needs both shelves
func TestChannelsWithOppositePrioritiesSplittingALineDoNotDeadlock(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locA := seedLevel(t, conn, 3, 0)
	locB := seedSecondLocation(t, conn, itemID, 3)
	pid := productOf(t, conn, itemID)
	chX := someChannel(t, conn)
	var chY uuid.UUID
	slug := "lock-" + uuid.NewString()[:8]
	if err := conn.QueryRow(`INSERT INTO channels (slug, name, currency_code, default_locale) VALUES ($1, $1, 'USD', 'en') RETURNING id`, slug).Scan(&chY); err != nil {
		t.Fatalf("seed second channel: %v", err)
	}
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM channels WHERE id = $1`, chY) })
	attachLocation(t, conn, chX, locA, 0)
	attachLocation(t, conn, chX, locB, 1)
	attachLocation(t, conn, chY, locB, 0)
	attachLocation(t, conn, chY, locA, 1)
	s := reserveSvc(t, conn, nil)

	for round := range 40 {
		if _, err := conn.Exec(`UPDATE inventory_levels SET quantity = 3, reserved_quantity = 0 WHERE inventory_item_id = $1`, itemID); err != nil {
			t.Fatalf("restock: %v", err)
		}
		// 4 of the 6: whoever is first takes one shelf whole and one unit of the other, and the 2 left don't cover the second
		_, errs := placeTogether(t, s, conn,
			togetherOrder{chX, []uuid.UUID{pid}, 4},
			togetherOrder{chY, []uuid.UUID{pid}, 4},
		)
		placed := 0
		for i, err := range errs {
			switch {
			case err == nil:
				placed++
			case !errors.Is(err, ErrInsufficientStock):
				t.Fatalf("round %d, order %d: %v, want it placed or refused for stock", round, i, err)
			}
		}
		if placed != 1 {
			t.Fatalf("round %d: %d orders placed, want exactly one of the two to get its 4 of 6", round, placed)
		}
	}
}

// A cancel and a shipment walk the order's cells in map order, against a placement holding the same products
func TestAPlacementAndACancelOrShipmentOfTheSameProductsDoNotDeadlock(t *testing.T) {
	conn := recomputeDB(t)
	ch, pidA, pidB, _, _ := twoProductsOneChannel(t, conn)
	s := reserveSvc(t, conn, nil)
	ctx := context.Background()

	for round := range 40 {
		earlier := seedOrder(t, conn, ch)
		lineA, lineB := seedOrderLine(t, conn, earlier, 1), seedOrderLine(t, conn, earlier, 1)
		if _, err := s.Reserve(ctx, ch, earlier, []ReserveLine{
			{ProductID: pidB, OrderLineID: lineB, Quantity: 1},
			{ProductID: pidA, OrderLineID: lineA, Quantity: 1},
		}); err != nil {
			t.Fatalf("round %d: reserve the earlier order: %v", round, err)
		}
		var settleErr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			if round%2 == 0 {
				settleErr = s.ReleaseForOrder(ctx, earlier, ReasonOrderCancelled)
			} else {
				settleErr = s.FulfillLines(ctx, earlier, []FulfillLineQty{{OrderLineID: lineA, Quantity: 1}, {OrderLineID: lineB, Quantity: 1}})
			}
		}()
		_, errs := placeTogether(t, s, conn, togetherOrder{ch, []uuid.UUID{pidA, pidB}, 1})
		<-done
		if settleErr != nil || errs[0] != nil {
			t.Fatalf("round %d: settle = %v, placement = %v", round, settleErr, errs[0])
		}
	}
}

// A transfer locks its source cells in item order, which is not the order an order's lines come in
func TestAPlacementAndATransferOfTheSameProductsDoNotDeadlock(t *testing.T) {
	rig := newTransferRig(t, 100000, 0)
	_, second := rig.secondProduct(100000)
	ch := someChannel(t, rig.conn)
	attachLocation(t, rig.conn, ch, rig.source, 0)
	ctx := context.Background()

	for round := range 20 {
		draft := rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 1}, TransferLineInput{ProductID: second, Quantity: 1})
		products := []uuid.UUID{rig.product, second}
		if round%2 == 1 {
			products = []uuid.UUID{second, rig.product}
		}
		var shipErr error
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, shipErr = rig.svc.ShipTransfer(ctx, draft.ID, Actor{})
		}()
		_, errs := placeTogether(t, rig.svc, rig.conn, togetherOrder{ch, products, 1})
		<-done
		if shipErr != nil || errs[0] != nil {
			t.Fatalf("round %d: ship = %v, placement = %v", round, shipErr, errs[0])
		}
	}
}

// The locks are there so the last units are sold once - ten shoppers after three units get three
func TestOrdersCompetingForTheLastUnitsNeverTakeMoreThanThereAre(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locID := seedLevel(t, conn, 3, 0)
	pid := productOf(t, conn, itemID)
	ch := someChannel(t, conn)
	attachLocation(t, conn, ch, locID, 0)
	s := reserveSvc(t, conn, nil)

	orders := make([]togetherOrder, 10)
	for i := range orders {
		orders[i] = togetherOrder{ch, []uuid.UUID{pid}, 1}
	}
	_, errs := placeTogether(t, s, conn, orders...)
	placed := 0
	for i, err := range errs {
		switch {
		case err == nil:
			placed++
		case !errors.Is(err, ErrInsufficientStock):
			t.Fatalf("order %d: %v, want it placed or refused for stock", i, err)
		}
	}
	if placed != 3 {
		t.Errorf("%d of 10 orders placed for 3 units, want 3", placed)
	}
	if got := readReserved(t, conn, itemID, locID); got != 3 {
		t.Errorf("reserved = %v, want the 3 on hand", got)
	}
}
