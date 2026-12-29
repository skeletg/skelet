package inventory

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"
)

// The newest manual ledger row of a cell, with the reason's code and the actor it was written under
type adjustmentRow struct {
	delta       float64
	reason      string
	reasonCode  sql.NullString
	admin       uuid.NullUUID
	integration uuid.NullUUID
	note        string
}

func manualRows(t *testing.T, conn *sql.DB, itemID, locID uuid.UUID) []adjustmentRow {
	t.Helper()
	rows, err := conn.Query(`
		SELECT r.quantity_delta, r.reason, ar.code, r.admin_id, r.integration_id, r.note
		FROM inventory_reservations r
		LEFT JOIN inventory_adjustment_reasons ar ON ar.id = r.adjustment_reason_id
		WHERE r.inventory_item_id = $1 AND r.location_id = $2
		ORDER BY r.created_at, r.id`, itemID, locID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []adjustmentRow
	for rows.Next() {
		var r adjustmentRow
		if err := rows.Scan(&r.delta, &r.reason, &r.reasonCode, &r.admin, &r.integration, &r.note); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func seedReason(t *testing.T, svc *Service, active bool) AdjustmentReason {
	t.Helper()
	reason, err := svc.CreateAdjustmentReason(context.Background(), CreateAdjustmentReasonInput{Code: "t-" + uuid.NewString()[:8], Name: "Test reason", IsActive: active, SortOrder: 900})
	if err != nil {
		t.Fatal(err)
	}
	return reason
}

func TestAnAdjustmentStoresItsReasonAndWhoMadeIt(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locID := seedLevel(t, conn, 10, 0)
	productID := productOf(t, conn, itemID)
	svc := reserveSvc(t, conn, nil)
	sink := newStockSink()
	svc.SetEventBus(sink.bus)
	ctx := context.Background()
	reason := seedReason(t, svc, true)

	var integrationID uuid.UUID
	if err := conn.QueryRow(`INSERT INTO integrations (name, token_hash) VALUES ('ERP sync', $1) RETURNING id`, uuid.NewString()).Scan(&integrationID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM integrations WHERE id = $1`, integrationID) })

	// With a reason, through a token: the ledger keeps both, and its own reason stays manual_adjustment
	level, err := svc.AdjustLevel(ctx, AdjustLevelInput{InventoryItemID: itemID, LocationID: locID, NewQuantity: 14, IntegrationID: &integrationID, ReasonCode: reason.Code, Note: "PO 4411"})
	if err != nil {
		t.Fatal(err)
	}
	if level.Quantity != 14 {
		t.Fatalf("quantity = %g, want 14", level.Quantity)
	}
	rows := manualRows(t, conn, itemID, locID)
	if len(rows) != 1 {
		t.Fatalf("ledger rows = %d, want 1", len(rows))
	}
	got := rows[0]
	if got.delta != 4 || got.reason != string(ReasonManualAdjustment) || got.reasonCode.String != reason.Code || got.note != "PO 4411" {
		t.Errorf("row = %+v, want +4 manual_adjustment under %q with the note", got, reason.Code)
	}
	if got.admin.Valid || got.integration.UUID != integrationID {
		t.Errorf("row actor = admin %v, integration %v - want the integration alone", got.admin, got.integration)
	}

	// Without one: exactly as before this existed
	if _, err := svc.AdjustLevel(ctx, AdjustLevelInput{InventoryItemID: itemID, LocationID: locID, NewQuantity: 12}); err != nil {
		t.Fatal(err)
	}
	rows = manualRows(t, conn, itemID, locID)
	if len(rows) != 2 || rows[1].delta != -2 || rows[1].reasonCode.Valid || rows[1].admin.Valid || rows[1].integration.Valid {
		t.Errorf("a reasonless adjustment wrote %+v, want -2 with no reason and no actor", rows[len(rows)-1])
	}

	// Neither counts as a hold
	if reserved := readReserved(t, conn, itemID, locID); reserved != 0 {
		t.Errorf("reserved = %g after two adjustments, want 0", reserved)
	}

	// The event keeps the ledger's reason and adds the merchant's code, null when there is none
	seen := sink.drain(t)
	if len(seen) != 2 {
		t.Fatalf("stock.changed fired %d times, want 2", len(seen))
	}
	first, second := seen[0], seen[1]
	if first.Delta != 4 {
		first, second = second, first
	}
	if first.Reason != ReasonManualAdjustment || first.AdjustmentReason == nil || *first.AdjustmentReason != reason.Code ||
		first.ProductID != productID || first.LocationID != locID || first.Before != 10 || first.After != 14 {
		t.Errorf("event with a reason = %+v", first)
	}
	if second.Reason != ReasonManualAdjustment || second.AdjustmentReason != nil || second.Before != 14 || second.After != 12 {
		t.Errorf("event without a reason = %+v", second)
	}

	// A reason a stock change names can't be deleted, only switched off
	if err := svc.DeleteAdjustmentReason(ctx, reason.ID); !errors.Is(err, ErrReasonInUse) {
		t.Errorf("delete of a used reason: err = %v, want ErrReasonInUse", err)
	}
}

func TestAnUnknownOrInactiveReasonChangesNoStock(t *testing.T) {
	conn := recomputeDB(t)
	itemID, locID := seedLevel(t, conn, 10, 0)
	svc := reserveSvc(t, conn, nil)
	sink := newStockSink()
	svc.SetEventBus(sink.bus)
	ctx := context.Background()
	inactive := seedReason(t, svc, false)

	for name, code := range map[string]string{"unknown": "no-such-" + uuid.NewString()[:8], "inactive": inactive.Code} {
		if _, err := svc.AdjustLevel(ctx, AdjustLevelInput{InventoryItemID: itemID, LocationID: locID, NewQuantity: 3, ReasonCode: code}); !errors.Is(err, ErrReasonUnknown) {
			t.Errorf("%s code: err = %v, want ErrReasonUnknown", name, err)
		}
	}
	if got := levelQuantity(t, conn, itemID, locID); got != 10 {
		t.Errorf("quantity = %g after two refused adjustments, want 10", got)
	}
	if rows := manualRows(t, conn, itemID, locID); len(rows) != 0 {
		t.Errorf("refused adjustments wrote %d ledger rows", len(rows))
	}
	if seen := sink.drain(t); len(seen) != 0 {
		t.Errorf("refused adjustments fired %d events", len(seen))
	}

	// Flat mode refuses the per-location write first, reason or not
	svc.SetFlatModeToggle(toggle(true))
	if _, err := svc.AdjustLevel(ctx, AdjustLevelInput{InventoryItemID: itemID, LocationID: locID, NewQuantity: 3, ReasonCode: inactive.Code}); !errors.Is(err, ErrFlatModePerLocation) {
		t.Errorf("flat mode: err = %v, want ErrFlatModePerLocation", err)
	}
}
