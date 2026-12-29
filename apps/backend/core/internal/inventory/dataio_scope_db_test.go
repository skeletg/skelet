package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	dbsqlc "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

type skuTable map[string]uuid.UUID

func (s skuTable) ProductIDBySKU(_ context.Context, sku string) (uuid.UUID, error) {
	id, ok := s[sku]
	if !ok {
		return uuid.Nil, errors.New("no such product")
	}
	return id, nil
}

// Answers for the rule wiring applies: which products the import's actor may not touch, and how often it was asked
type scopeTable struct {
	refused map[uuid.UUID]bool
	failing map[uuid.UUID]error
	asked   map[uuid.UUID]int
}

func (s *scopeTable) MayChange(_ context.Context, productID uuid.UUID) error {
	if s.asked == nil {
		s.asked = map[uuid.UUID]int{}
	}
	s.asked[productID]++
	if err := s.failing[productID]; err != nil {
		return err
	}
	if s.refused[productID] {
		return ErrStockOutOfScope
	}
	return nil
}

type stockRig struct {
	t        *testing.T
	conn     *sql.DB
	reg      *dataio.Registry
	scope    *scopeTable
	location string
	mine     uuid.UUID
	theirs   uuid.UUID
}

// Two tracked products with five each at one location: one the importing admin may change, one listed where they may not
func newStockRig(t *testing.T) *stockRig {
	t.Helper()
	conn := testdb.Require(t)
	queries, tx := dbsqlc.New(conn), txrunner.New(conn)
	svc := NewService(NewRepository(queries, tx), tx)
	rig := &stockRig{t: t, conn: conn, reg: dataio.NewRegistry(), scope: &scopeTable{refused: map[uuid.UUID]bool{}}}

	sfx := uuid.NewString()[:8]
	rig.location = "scope-" + sfx
	var typeID, locID uuid.UUID
	rig.scan(&typeID, `INSERT INTO catalog_product_types (slug, name) VALUES ($1, 'scope fixture') RETURNING id`, "scope-type-"+sfx)
	rig.scan(&locID, `INSERT INTO inventory_locations (slug, name) VALUES ($1, 'scope fixture') RETURNING id`, rig.location)
	skus := skuTable{}
	for _, p := range []struct {
		sku string
		id  *uuid.UUID
	}{{"MINE", &rig.mine}, {"THEIRS", &rig.theirs}} {
		var item uuid.UUID
		rig.scan(p.id, `INSERT INTO catalog_products (product_type_id, sku, url, kind) VALUES ($1, $2, $2, 'simple') RETURNING id`, typeID, p.sku+"-"+sfx)
		rig.scan(&item, `INSERT INTO inventory_items (product_id, tracked) VALUES ($1, true) RETURNING id`, *p.id)
		if _, err := conn.Exec(`INSERT INTO inventory_levels (inventory_item_id, location_id, quantity) VALUES ($1, $2, 5)`, item, locID); err != nil {
			t.Fatal(err)
		}
		skus[p.sku] = *p.id
	}
	rig.scope.refused[rig.theirs] = true
	t.Cleanup(func() {
		_, _ = conn.Exec(`DELETE FROM catalog_products WHERE id IN ($1, $2)`, rig.mine, rig.theirs)
		_, _ = conn.Exec(`DELETE FROM catalog_product_types WHERE id = $1`, typeID)
		_, _ = conn.Exec(`DELETE FROM inventory_locations WHERE id = $1`, locID)
	})
	rig.reg.Register(LevelResource(queries, svc, skus, rig.scope))
	return rig
}

func (r *stockRig) scan(dest any, q string, args ...any) {
	r.t.Helper()
	if err := r.conn.QueryRow(q, args...).Scan(dest); err != nil {
		r.t.Fatalf("%s: %v", q, err)
	}
}

func (r *stockRig) stock(product uuid.UUID) (qty float64, backorderable bool) {
	r.t.Helper()
	r.scan(&qty, `SELECT l.quantity FROM inventory_levels l JOIN inventory_items i ON i.id = l.inventory_item_id WHERE i.product_id = $1`, product)
	r.scan(&backorderable, `SELECT backorderable FROM inventory_items WHERE product_id = $1`, product)
	return qty, backorderable
}

func (r *stockRig) importRows(dryRun bool, rows ...string) dataio.ImportResult {
	r.t.Helper()
	o := dataio.NewOpts(nil)
	o.DryRun = dryRun
	body := "sku,location,quantity,backorderable\n" + strings.ReplaceAll(strings.Join(rows, "\n"), "{loc}", r.location) + "\n"
	res, err := r.reg.Import(context.Background(), dataio.Run{Resource: "inventory_levels", Format: dataio.FormatCSV, Opts: o}, strings.NewReader(body))
	if err != nil {
		r.t.Fatalf("import: %v", err)
	}
	return res
}

// The stock import took inventory.manage on whatever channel the upload named and never looked at the channel again, so an
// admin scoped to one channel could rewrite stock for products listed only on another
func TestAStockImportLeavesAloneWhatItsUploaderMayNotChange(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("dry run %v", dryRun), func(t *testing.T) {
			rig := newStockRig(t)
			res := rig.importRows(dryRun, "MINE,{loc},9,true", "THEIRS,{loc},9,true", "THEIRS,{loc},7,")

			if res.Updated != 1 || res.Failed != 2 || len(res.Errors) != 2 {
				t.Fatalf("%d updated, %d failed, errors %+v - want my row applied and both of theirs refused", res.Updated, res.Failed, res.Errors)
			}
			for _, e := range res.Errors {
				if e.Ref != "THEIRS" || !strings.Contains(e.Message, `sku "THEIRS"`) || !strings.Contains(e.Message, "listed on a channel you don't manage") {
					t.Errorf("row error %+v, want one naming the SKU and saying why", e)
				}
			}
			if qty, backorder := rig.stock(rig.theirs); qty != 5 || backorder {
				t.Errorf("their product now has %v in stock, backorderable %v - want it untouched at 5", qty, backorder)
			}
			wantMine := 9.0
			if dryRun {
				wantMine = 5
			}
			if qty, backorder := rig.stock(rig.mine); qty != wantMine || backorder == dryRun {
				t.Errorf("my product has %v in stock, backorderable %v - want %v, and the flag set only on a live run", qty, backorder, wantMine)
			}
			// Two rows on one product ask once: a file is often every location of the same few thousand products
			if rig.scope.asked[rig.theirs] != 1 || rig.scope.asked[rig.mine] != 1 {
				t.Errorf("asked %v, want each product decided once", rig.scope.asked)
			}
		})
	}
}

// A lookup that fails says nothing about the next row, and is not the uploader's fault
func TestAStockScopeLookupFailureFailsItsRowOnly(t *testing.T) {
	rig := newStockRig(t)
	rig.scope.failing = map[uuid.UUID]error{rig.mine: errors.New("connection reset")}
	res := rig.importRows(false, "MINE,{loc},9,", "MINE,{loc},8,")
	if res.Failed != 2 || !strings.Contains(res.Errors[0].Message, "connection reset") || strings.Contains(res.Errors[0].Message, "don't manage") {
		t.Fatalf("%+v, want both rows failed on the lookup's own error", res.Errors)
	}
	if rig.scope.asked[rig.mine] != 2 {
		t.Errorf("asked %d times, want a failed lookup tried again on the next row", rig.scope.asked[rig.mine])
	}
	if qty, _ := rig.stock(rig.mine); qty != 5 {
		t.Errorf("stock is %v after two failed rows, want 5", qty)
	}
}

func TestAStockImportWithNoScopeRuleRefusesToStart(t *testing.T) {
	conn := testdb.Require(t)
	queries, tx := dbsqlc.New(conn), txrunner.New(conn)
	reg := dataio.NewRegistry()
	reg.Register(LevelResource(queries, NewService(NewRepository(queries, tx), tx), skuTable{}, nil))
	_, err := reg.Import(context.Background(), dataio.Run{Resource: "inventory_levels", Format: dataio.FormatCSV}, strings.NewReader("sku,location,quantity\nA,x,1\n"))
	if err == nil {
		t.Fatal("a stock import with nothing to decide whose stock it may change ran anyway")
	}
}
