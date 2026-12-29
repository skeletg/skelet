package inventory

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	dbsqlc "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// The two modes read different columns and nothing syncs them, so the flip is only safe if these backfills carry the stock across - a wrong answer here reads the whole catalogue as out of stock DB-backed because the arithmetic lives in SQL, including the reserved clamp

func modeMigrateSvc(t *testing.T, conn *sql.DB) *Service {
	t.Helper()
	queries := dbsqlc.New(conn)
	txMgr := txrunner.New(conn)
	return NewService(NewRepository(queries, txMgr), txMgr)
}

// One product with two locations, so the sum across locations is what gets asserted
func seedTwoLocations(t *testing.T, conn *sql.DB, qtyA, resA, qtyB, resB float64) (itemID, locA, locB uuid.UUID, sku string) {
	t.Helper()
	ctx := context.Background()
	suffix := uuid.NewString()[:8]
	sku = "MODEMIG-" + suffix

	// Its own product type - a freshly migrated database has none, and borrowing whichever one
	// another package's test happens to have made races that package's cleanup
	var typeID uuid.UUID
	if err := conn.QueryRowContext(ctx,
		`INSERT INTO catalog_product_types (slug, name, tracks_inventory)
		 VALUES ($1, $2, true) RETURNING id`,
		"modemig-type-"+suffix, "mode migrate fixture").Scan(&typeID); err != nil {
		t.Fatalf("seed product type: %v", err)
	}
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM catalog_product_types WHERE id = $1`, typeID) }) // runs after the product delete registered below
	var productID uuid.UUID
	if err := conn.QueryRowContext(ctx,
		`INSERT INTO catalog_products (product_type_id, sku, url, kind)
		 VALUES ($1, $2, $3, 'simple') RETURNING id`,
		typeID, sku, "modemig-"+suffix).Scan(&productID); err != nil {
		t.Fatalf("seed product: %v", err)
	}
	if err := conn.QueryRowContext(ctx,
		`INSERT INTO inventory_items (product_id, tracked, quantity) VALUES ($1, true, 0) RETURNING id`,
		productID).Scan(&itemID); err != nil {
		t.Fatalf("seed item: %v", err)
	}
	for i, spec := range []struct {
		qty, res float64
		id       *uuid.UUID
	}{{qtyA, resA, &locA}, {qtyB, resB, &locB}} {
		slug := "mm-" + suffix + string(rune('a'+i))
		if err := conn.QueryRowContext(ctx,
			`INSERT INTO inventory_locations (slug, name, is_active) VALUES ($1, $2, true) RETURNING id`,
			slug, "mode migrate fixture").Scan(spec.id); err != nil {
			t.Fatalf("seed location: %v", err)
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO inventory_levels (inventory_item_id, location_id, quantity, reserved_quantity)
			 VALUES ($1, $2, $3, $4)`, itemID, *spec.id, spec.qty, spec.res); err != nil {
			t.Fatalf("seed level: %v", err)
		}
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(`DELETE FROM catalog_products WHERE id = $1`, productID)
		_, _ = conn.Exec(`DELETE FROM inventory_locations WHERE id = ANY($1)`, []uuid.UUID{locA, locB})
	})
	return itemID, locA, locB, sku
}

func itemQuantity(t *testing.T, conn *sql.DB, itemID uuid.UUID) float64 {
	t.Helper()
	var q float64
	if err := conn.QueryRow(`SELECT quantity FROM inventory_items WHERE id = $1`, itemID).Scan(&q); err != nil {
		t.Fatalf("read item quantity: %v", err)
	}
	return q
}

func levelQuantity(t *testing.T, conn *sql.DB, itemID, locID uuid.UUID) float64 {
	t.Helper()
	var q float64
	err := conn.QueryRow(`SELECT quantity FROM inventory_levels WHERE inventory_item_id = $1 AND location_id = $2`,
		itemID, locID).Scan(&q)
	if err == sql.ErrNoRows {
		return -1 // no row at all, distinct from a zeroed one
	}
	if err != nil {
		t.Fatalf("read level quantity: %v", err)
	}
	return q
}

func TestMigrateToFlatModeSumsSalableAcrossLocations(t *testing.T) {
	conn := testdb.Require(t)
	svc := modeMigrateSvc(t, conn)
	ctx := context.Background()

	// 10 with 3 held, plus 5 with none held, is 12 salable
	itemID, _, _, sku := seedTwoLocations(t, conn, 10, 3, 5, 0)

	rows, changed, err := svc.MigrateToFlatMode(ctx, true)
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if changed == 0 {
		t.Fatal("dry run reported nothing to change")
	}
	var found bool
	for _, r := range rows {
		if r.SKU == sku {
			found = true
			if r.Current != 0 || r.New != 12 {
				t.Fatalf("dry run for %s: %g -> %g, want 0 -> 12", sku, r.Current, r.New)
			}
		}
	}
	if !found {
		t.Fatalf("dry run did not mention %s", sku)
	}
	// a dry run must not have written
	if q := itemQuantity(t, conn, itemID); q != 0 {
		t.Fatalf("dry run wrote quantity = %g, want 0", q)
	}

	if _, _, err := svc.MigrateToFlatMode(ctx, false); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if q := itemQuantity(t, conn, itemID); q != 12 {
		t.Fatalf("quantity = %g, want 12 (salable, not raw physical 15)", q)
	}

	// idempotent - the second pass has nothing left to change
	if _, n, err := svc.MigrateToFlatMode(ctx, false); err != nil || n != 0 {
		t.Fatalf("second pass changed %d rows (err %v), want 0", n, err)
	}
}

func TestMigrateToFlatModeClampsReserved(t *testing.T) {
	conn := testdb.Require(t)
	svc := modeMigrateSvc(t, conn)

	// A drifted NEGATIVE reserved must not inflate, and reserved above quantity must not go negative
	itemID, _, _, _ := seedTwoLocations(t, conn, 4, -6, 2, 9)

	if _, _, err := svc.MigrateToFlatMode(context.Background(), false); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// 4 - max(-6,0) = 4, and max(2-9, 0) = 0
	if q := itemQuantity(t, conn, itemID); q != 4 {
		t.Fatalf("quantity = %g, want 4 (negative reserved clamped, over-reserved cell floored)", q)
	}
}

func TestMigrateToMultiLocationModeParksAtOneLocation(t *testing.T) {
	conn := testdb.Require(t)
	svc := modeMigrateSvc(t, conn)
	ctx := context.Background()

	itemID, locA, locB, _ := seedTwoLocations(t, conn, 7, 0, 3, 0)
	if _, err := conn.ExecContext(ctx, `UPDATE inventory_items SET quantity = 9 WHERE id = $1`, itemID); err != nil {
		t.Fatalf("set flat quantity: %v", err)
	}

	if _, _, err := svc.MigrateToMultiLocationMode(ctx, locA, false); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if q := levelQuantity(t, conn, itemID, locA); q != 9 {
		t.Fatalf("target location quantity = %g, want 9", q)
	}
	// the other location's stale stock must not add on top of what landed at the target
	if q := levelQuantity(t, conn, itemID, locB); q != 0 {
		t.Fatalf("other location quantity = %g, want 0", q)
	}

	if _, _, err := svc.MigrateToMultiLocationMode(ctx, locA, false); err != nil {
		t.Fatalf("second pass: %v", err)
	}
	if q := levelQuantity(t, conn, itemID, locA); q != 9 {
		t.Fatalf("after second pass quantity = %g, want 9 (idempotent)", q)
	}
}

func TestMigrateToMultiLocationModeRejectsInactiveLocation(t *testing.T) {
	conn := testdb.Require(t)
	svc := modeMigrateSvc(t, conn)
	ctx := context.Background()

	_, locA, _, _ := seedTwoLocations(t, conn, 1, 0, 1, 0)
	if _, err := conn.ExecContext(ctx, `UPDATE inventory_locations SET is_active = false WHERE id = $1`, locA); err != nil {
		t.Fatalf("deactivate: %v", err)
	}
	if _, _, err := svc.MigrateToMultiLocationMode(ctx, locA, false); err == nil {
		t.Fatal("parking stock at an inactive location was accepted - it would be unsellable")
	}
}

// Stock on a truck is in no level and in no item quantity. Either migration would carry across everything but that, and
// the shipment would be gone when it arrived - so both refuse, the dry run too, and say which transfers to finish first
func TestModeMigrationRefusesWhileATransferIsInTransit(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	transfer := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 4})

	for _, dryRun := range []bool{true, false} {
		_, _, err := rig.svc.MigrateToFlatMode(ctx, dryRun)
		if !errors.Is(err, ErrTransfersInTransit) || !strings.Contains(err.Error(), "receive or cancel") || !strings.Contains(err.Error(), transfer.Number) {
			t.Errorf("to flat, dry run %v: err = %v, want ErrTransfersInTransit naming %s", dryRun, err, transfer.Number)
		}
		_, _, err = rig.svc.MigrateToMultiLocationMode(ctx, rig.source, dryRun)
		if !errors.Is(err, ErrTransfersInTransit) || !strings.Contains(err.Error(), transfer.Number) {
			t.Errorf("to multi-location, dry run %v: err = %v, want ErrTransfersInTransit naming %s", dryRun, err, transfer.Number)
		}
	}
	// Nothing was carried either way
	if q := itemQuantity(t, rig.conn, rig.item); q != 0 {
		t.Errorf("item quantity = %g after refused migrations, want 0", q)
	}
	if source, destination := levelQuantity(t, rig.conn, rig.item, rig.source), levelQuantity(t, rig.conn, rig.item, rig.destination); source != 6 || destination != 2 {
		t.Errorf("levels = %g and %g after refused migrations, want 6 and 2", source, destination)
	}

	// A draft holds nothing, and a received transfer has landed: neither is in the way
	rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 1})
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: transfer.ID}); err != nil {
		t.Fatal(err)
	}
	rows, _, err := rig.svc.MigrateToFlatMode(ctx, true)
	if err != nil {
		t.Fatalf("to flat once the transfer is received: %v", err)
	}
	var found bool
	for _, row := range rows {
		if row.SKU == rig.sku {
			found = true
			if row.New != 12 {
				t.Errorf("dry run for %s: -> %g, want the 12 now on the two shelves", rig.sku, row.New)
			}
		}
	}
	if !found {
		t.Errorf("dry run did not mention %s", rig.sku)
	}
	if _, _, err := rig.svc.MigrateToMultiLocationMode(ctx, rig.source, true); err != nil {
		t.Errorf("to multi-location once the transfer is received: %v", err)
	}
}
