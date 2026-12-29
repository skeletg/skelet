package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	dbsqlc "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

func (r *stockRig) importWithReason(dryRun bool, reason string, rows ...string) (dataio.ImportResult, error) {
	r.t.Helper()
	o := dataio.NewOpts(map[string]string{"reason": reason})
	o.DryRun = dryRun
	body := "sku,location,quantity\n" + strings.ReplaceAll(strings.Join(rows, "\n"), "{loc}", r.location) + "\n"
	return r.reg.Import(context.Background(), dataio.Run{Resource: "inventory_levels", Format: dataio.FormatCSV, Opts: o}, strings.NewReader(body))
}

// The reason code and note of every manual ledger row written for a product
func (r *stockRig) ledger(product uuid.UUID) (codes, notes []string) {
	r.t.Helper()
	rows, err := r.conn.Query(`
		SELECT COALESCE(ar.code, ''), res.note
		FROM inventory_reservations res
		JOIN inventory_items i ON i.id = res.inventory_item_id
		LEFT JOIN inventory_adjustment_reasons ar ON ar.id = res.adjustment_reason_id
		WHERE i.product_id = $1 ORDER BY res.created_at, res.id`, product)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var code, note string
		if err := rows.Scan(&code, &note); err != nil {
			r.t.Fatal(err)
		}
		codes, notes = append(codes, code), append(notes, note)
	}
	if err := rows.Err(); err != nil {
		r.t.Fatal(err)
	}
	return codes, notes
}

func TestAStockImportGivesEveryAdjustmentItMakesItsReason(t *testing.T) {
	rig := newStockRig(t)
	rig.scope.refused = map[uuid.UUID]bool{} // both products are the importer's to change here
	svc := NewService(NewRepository(dbsqlc.New(rig.conn), txrunner.New(rig.conn)), txrunner.New(rig.conn))
	reason := seedReason(t, svc, true)

	res, err := rig.importWithReason(false, reason.Code, "MINE,{loc},9", "THEIRS,{loc},2")
	if err != nil || res.Updated != 2 || res.Failed != 0 {
		t.Fatalf("import = %+v, %v - want both rows applied", res, err)
	}
	for _, product := range []uuid.UUID{rig.mine, rig.theirs} {
		codes, notes := rig.ledger(product)
		if len(codes) != 1 || codes[0] != reason.Code || notes[0] != "bulk import" {
			t.Errorf("ledger = reasons %v, notes %v - want one row under %q with the default note", codes, notes, reason.Code)
		}
	}

	// No reason option: rows land as they always did
	if res, err := rig.importWithReason(false, "", "MINE,{loc},4"); err != nil || res.Updated != 1 {
		t.Fatalf("reasonless import = %+v, %v", res, err)
	}
	if codes, _ := rig.ledger(rig.mine); len(codes) != 2 || codes[1] != "" {
		t.Errorf("ledger reasons = %v, want the second row to have none", codes)
	}
}

func TestAStockImportWithAnUnknownReasonWritesNothing(t *testing.T) {
	for _, dryRun := range []bool{false, true} {
		t.Run(fmt.Sprintf("dry run %v", dryRun), func(t *testing.T) {
			rig := newStockRig(t)
			rig.scope.refused = map[uuid.UUID]bool{}
			svc := NewService(NewRepository(dbsqlc.New(rig.conn), txrunner.New(rig.conn)), txrunner.New(rig.conn))
			inactive := seedReason(t, svc, false)

			for name, code := range map[string]string{"unknown": "no-such-" + uuid.NewString()[:8], "inactive": inactive.Code} {
				res, err := rig.importWithReason(dryRun, code, "MINE,{loc},9", "THEIRS,{loc},2")
				if !errors.Is(err, ErrReasonUnknown) {
					t.Errorf("%s reason: import = %+v, err %v - want the run refused with ErrReasonUnknown", name, res, err)
				}
			}
			if qty, _ := rig.stock(rig.mine); qty != 5 {
				t.Errorf("stock = %v after refused runs, want 5", qty)
			}
			if codes, _ := rig.ledger(rig.mine); len(codes) != 0 {
				t.Errorf("refused runs wrote %d ledger rows", len(codes))
			}
		})
	}
}
