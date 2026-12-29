package inventory

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// What one history entry says, in the terms the assertions use
type historyLine struct {
	reason Reason
	delta  float64
}

func historyLines(entries []StockHistoryEntry) []historyLine {
	out := make([]historyLine, len(entries))
	for i, e := range entries {
		out[i] = historyLine{e.Reason, e.QuantityDelta}
	}
	return out
}

func sameHistory(got []StockHistoryEntry, want ...historyLine) bool {
	lines := historyLines(got)
	if len(lines) != len(want) {
		return false
	}
	for i := range lines {
		if lines[i] != want[i] {
			return false
		}
	}
	return true
}

func TestAProductsStockHistoryIsItsAdjustmentsAndTransferMovements(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	admin := rig.admin()
	erp := rig.integration("ERP sync")
	reason := seedReason(t, rig.svc, true)

	// An adjustment from before reasons existed: no reason, nobody named
	if _, err := rig.conn.Exec(`INSERT INTO inventory_reservations (inventory_item_id, location_id, quantity_delta, reason, note, created_at)
		VALUES ($1, $2, 10, 'manual_adjustment', 'opening stock', now() - interval '30 days')`, rig.item, rig.source); err != nil {
		t.Fatal(err)
	}
	// An order's hold, settled long ago - not history, and what pruning is for
	channel := someChannel(t, rig.conn)
	order := seedOrder(t, rig.conn, channel)
	for _, row := range []struct {
		delta  float64
		reason Reason
	}{{-1, ReasonOrderPlaced}, {1, ReasonOrderCancelled}} {
		if _, err := rig.conn.Exec(`INSERT INTO inventory_reservations (inventory_item_id, location_id, quantity_delta, reason, order_id, created_at)
			VALUES ($1, $2, $3, $4, $5, now() - interval '20 days')`, rig.item, rig.source, row.delta, row.reason, order); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := rig.svc.AdjustLevel(ctx, AdjustLevelInput{InventoryItemID: rig.item, LocationID: rig.source, NewQuantity: 12, IntegrationID: &erp, ReasonCode: reason.Code, Note: "PO 4411"}); err != nil {
		t.Fatal(err)
	}
	draft := rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 4})
	if _, err := rig.svc.ShipTransfer(ctx, draft.ID, Actor{AdminID: &admin}); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: draft.ID, Actor: Actor{AdminID: &admin}}); err != nil {
		t.Fatal(err)
	}
	turnedBack := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 1})
	if _, err := rig.svc.CancelTransfer(ctx, turnedBack.ID, Actor{}); err != nil {
		t.Fatal(err)
	}

	want := []historyLine{
		{ReasonTransferCancelled, 1},
		{ReasonTransferShipped, -1},
		{ReasonTransferReceived, 4},
		{ReasonTransferShipped, -4},
		{ReasonManualAdjustment, 2},
		{ReasonManualAdjustment, 10},
	}
	all, err := rig.svc.StockHistory(ctx, rig.product, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !sameHistory(all, want...) {
		t.Fatalf("history = %+v\n   want %+v, newest first, with no order hold among them", historyLines(all), want)
	}
	if n, err := rig.svc.CountStockHistory(ctx, rig.product); err != nil || n != 6 {
		t.Errorf("count = %d, %v - want 6", n, err)
	}

	// Each kind says where, and which transfer or reason is behind it
	cancelled, received, shipped, adjusted, opening := all[0], all[2], all[3], all[4], all[5]
	if cancelled.LocationID != rig.source || cancelled.TransferID == nil || *cancelled.TransferID != turnedBack.ID || cancelled.ActorName != nil {
		t.Errorf("the cancelled entry = %+v, want it at the source under the transfer that turned back, by nobody", cancelled)
	}
	if received.LocationID != rig.destination || received.TransferID == nil || *received.TransferID != draft.ID {
		t.Errorf("the received entry = %+v, want it at the destination under the first transfer", received)
	}
	if shipped.LocationID != rig.source || shipped.TransferID == nil || *shipped.TransferID != draft.ID || shipped.AdjustmentReasonID != nil ||
		shipped.ActorName == nil || *shipped.ActorName != "Ada Stock" || shipped.AdminID == nil {
		t.Errorf("the shipped entry = %+v, want it at the source under the first transfer, by Ada Stock", shipped)
	}
	// A change made through an API token names the integration
	if adjusted.AdjustmentReasonID == nil || *adjusted.AdjustmentReasonID != reason.ID || adjusted.Note != "PO 4411" || adjusted.TransferID != nil ||
		adjusted.ActorName == nil || *adjusted.ActorName != "ERP sync" || adjusted.IntegrationID == nil || adjusted.AdminID != nil {
		t.Errorf("the adjustment = %+v, want its reason and note, by ERP sync", adjusted)
	}
	if opening.AdjustmentReasonID != nil || opening.ActorName != nil || opening.Note != "opening stock" || opening.TransferID != nil {
		t.Errorf("the old adjustment = %+v, want it with no reason and nobody named", opening)
	}
	// The transfers behind a page are read in one go
	transfers, err := rig.svc.GetTransfersByIDs(ctx, []uuid.UUID{draft.ID, turnedBack.ID, uuid.New()})
	if err != nil || len(transfers) != 2 || transfers[draft.ID].Number != draft.Number || transfers[draft.ID].Status != TransferReceived || transfers[turnedBack.ID].LineCount != 1 {
		t.Errorf("transfers by id = %+v, %v - want the two that exist", transfers, err)
	}

	// A page at a time, in the same order
	for offset, page := range map[int32][]historyLine{0: want[0:2], 2: want[2:4], 4: want[4:6], 6: nil} {
		got, err := rig.svc.StockHistory(ctx, rig.product, 2, offset)
		if err != nil {
			t.Fatal(err)
		}
		if !sameHistory(got, page...) {
			t.Errorf("page at offset %d = %+v, want %+v", offset, historyLines(got), page)
		}
	}

	// Pruning takes the settled order's chain and nothing of the history
	pruned, err := rig.svc.PruneSettledReservations(ctx, 24*time.Hour)
	if err != nil || pruned < 1 {
		t.Fatalf("prune = %d, %v - want the settled order's chain gone", pruned, err)
	}
	var holds int
	if err := rig.conn.QueryRow(`SELECT count(*) FROM inventory_reservations WHERE order_id = $1`, order).Scan(&holds); err != nil || holds != 0 {
		t.Fatalf("the order's rows after pruning = %d, %v - want 0, or this test proves nothing", holds, err)
	}
	after, err := rig.svc.StockHistory(ctx, rig.product, 50, 0)
	if err != nil || !sameHistory(after, want...) {
		t.Errorf("history after pruning = %+v, %v - want all six entries still there", historyLines(after), err)
	}

	// A product that was never stocked has no history, which is not an error
	if got, err := rig.svc.StockHistory(ctx, uuid.New(), 10, 0); err != nil || len(got) != 0 {
		t.Errorf("history of an unstocked product = %+v, %v - want empty", got, err)
	}
	if n, err := rig.svc.CountStockHistory(ctx, uuid.New()); err != nil || n != 0 {
		t.Errorf("count for an unstocked product = %d, %v - want 0", n, err)
	}
}

func TestIncomingStockIsWhatTransfersInTransitAreBringing(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	third := seedSecondLocation(t, rig.conn, rig.item, 0)
	rig.owns(third)
	_, other := rig.secondProduct(5)

	incoming := func() map[uuid.UUID]float64 {
		t.Helper()
		rows, err := rig.svc.IncomingForProduct(ctx, rig.product)
		if err != nil {
			t.Fatal(err)
		}
		out := make(map[uuid.UUID]float64, len(rows))
		for _, row := range rows {
			out[row.LocationID] = row.Quantity
		}
		return out
	}
	if got := incoming(); len(got) != 0 {
		t.Fatalf("incoming with no transfers = %v", got)
	}

	// A draft brings nothing; two transfers in transit to one destination add up; another product's line is its own
	rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 9})
	first := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 4}, TransferLineInput{ProductID: other, Quantity: 5})
	second := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 1.5})
	elsewhere, err := rig.svc.CreateTransfer(ctx, CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: third, Lines: []TransferLineInput{{ProductID: rig.product, Quantity: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.svc.ShipTransfer(ctx, elsewhere.ID, Actor{}); err != nil {
		t.Fatal(err)
	}
	if got := incoming(); len(got) != 2 || got[rig.destination] != 5.5 || got[third] != 2 {
		t.Errorf("incoming = %v, want 5.5 to the destination and 2 to the third location", got)
	}

	// It stops being incoming the moment it arrives, or turns back
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: first.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.svc.CancelTransfer(ctx, elsewhere.ID, Actor{}); err != nil {
		t.Fatal(err)
	}
	if got := incoming(); len(got) != 1 || got[rig.destination] != 1.5 {
		t.Errorf("incoming after one receipt and one cancel = %v, want only the 1.5 still on its way", got)
	}
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: second.ID}); err != nil {
		t.Fatal(err)
	}
	if got := incoming(); len(got) != 0 {
		t.Errorf("incoming once everything has landed = %v, want none", got)
	}
}
