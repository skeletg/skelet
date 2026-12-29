package inventory

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"testing"

	"github.com/google/uuid"
)

// Reads SKUs from the catalog table itself, so a deleted product is absent here the way it is in production
type dbProducts struct{ conn *sql.DB }

func (p dbProducts) GetProductIDBySKU(context.Context, string) (uuid.UUID, error) {
	return uuid.Nil, errors.New("not used")
}

func (p dbProducts) KitComponents(context.Context, uuid.UUID) ([]KitComponentRef, error) {
	return nil, nil
}

func (p dbProducts) ProductSKUs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	for _, id := range ids {
		var sku string
		switch err := p.conn.QueryRowContext(ctx, `SELECT sku FROM catalog_products WHERE id = $1`, id).Scan(&sku); {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return nil, err
		default:
			out[id] = sku
		}
	}
	return out, nil
}

// One product with stock at a source and a destination, a service over the live connection, and a sink for its events
type transferRig struct {
	t           *testing.T
	conn        *sql.DB
	svc         *Service
	sink        *stockSink
	item        uuid.UUID
	product     uuid.UUID
	sku         string
	source      uuid.UUID
	destination uuid.UUID
}

func newTransferRig(t *testing.T, atSource, atDestination float64) *transferRig {
	t.Helper()
	conn := recomputeDB(t)
	rig := &transferRig{t: t, conn: conn, sink: newStockSink()}
	rig.item, rig.source = seedLevel(t, conn, atSource, 0)
	rig.destination = seedSecondLocation(t, conn, rig.item, atDestination)
	rig.product = productOf(t, conn, rig.item)
	rig.sku = rig.skuOf(rig.product)
	rig.svc = reserveSvc(t, conn, nil)
	rig.svc.SetProductLookup(dbProducts{conn})
	rig.svc.SetEventBus(rig.sink.bus)
	rig.owns(rig.source, rig.destination)
	return rig
}

// Registered after the fixture's own cleanup, so it runs first: a transfer holds its locations, and its ledger rows
// hold the transfer
func (r *transferRig) owns(locations ...uuid.UUID) {
	r.t.Cleanup(func() {
		for _, loc := range locations {
			_, _ = r.conn.Exec(`DELETE FROM inventory_reservations WHERE transfer_id IN (SELECT id FROM inventory_transfers WHERE source_location_id = $1 OR destination_location_id = $1)`, loc)
			_, _ = r.conn.Exec(`DELETE FROM inventory_transfers WHERE source_location_id = $1 OR destination_location_id = $1`, loc)
		}
	})
}

func (r *transferRig) skuOf(product uuid.UUID) string {
	r.t.Helper()
	var sku string
	if err := r.conn.QueryRow(`SELECT sku FROM catalog_products WHERE id = $1`, product).Scan(&sku); err != nil {
		r.t.Fatal(err)
	}
	return sku
}

// A second product with stock at the rig's source
func (r *transferRig) secondProduct(atSource float64) (item, product uuid.UUID) {
	r.t.Helper()
	item, _ = seedLevel(r.t, r.conn, 0, 0)
	if _, err := r.conn.Exec(`INSERT INTO inventory_levels (inventory_item_id, location_id, quantity) VALUES ($1, $2, $3)`, item, r.source, atSource); err != nil {
		r.t.Fatal(err)
	}
	return item, productOf(r.t, r.conn, item)
}

func (r *transferRig) admin() uuid.UUID {
	r.t.Helper()
	var id uuid.UUID
	if err := r.conn.QueryRow(`INSERT INTO admin_users (email, password_hash, first_name, last_name) VALUES ($1, 'x', 'Ada', 'Stock') RETURNING id`,
		"tr-"+uuid.NewString()[:8]+"@example.invalid").Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _, _ = r.conn.Exec(`DELETE FROM admin_users WHERE id = $1`, id) })
	return id
}

func (r *transferRig) draft(lines ...TransferLineInput) Transfer {
	r.t.Helper()
	transfer, err := r.svc.CreateTransfer(context.Background(), CreateTransferInput{SourceLocationID: r.source, DestinationLocationID: r.destination, Lines: lines})
	if err != nil {
		r.t.Fatalf("create transfer: %v", err)
	}
	return transfer
}

func (r *transferRig) transfersNaming(location uuid.UUID) int {
	r.t.Helper()
	var n int
	if err := r.conn.QueryRow(`SELECT count(*) FROM inventory_transfers WHERE source_location_id = $1 OR destination_location_id = $1`, location).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func (r *transferRig) ledgerRows(item uuid.UUID) int {
	r.t.Helper()
	var n int
	if err := r.conn.QueryRow(`SELECT count(*) FROM inventory_reservations WHERE inventory_item_id = $1`, item).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

var transferNumber = regexp.MustCompile(`^TR-\d{6,}$`)

func TestADraftTransferIsSavedAndMovesNoStock(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	admin := rig.admin()

	transfer, err := rig.svc.CreateTransfer(ctx, CreateTransferInput{
		SourceLocationID:      rig.source,
		DestinationLocationID: rig.destination,
		Note:                  "  spring restock ",
		Lines:                 []TransferLineInput{{ProductID: rig.product, Quantity: 4}},
		Actor:                 Actor{AdminID: &admin},
	})
	if err != nil {
		t.Fatal(err)
	}
	if transfer.Status != TransferDraft || !transferNumber.MatchString(transfer.Number) || transfer.Note != "spring restock" {
		t.Errorf("transfer = %+v, want a draft numbered TR-000000 with its note trimmed", transfer)
	}
	if transfer.ShippedAt != nil || transfer.ReceivedAt != nil || transfer.CancelledAt != nil {
		t.Errorf("a draft has dates it has not earned: %+v", transfer)
	}
	if transfer.LineCount != 1 || len(transfer.Lines) != 1 {
		t.Fatalf("lines = %+v, want one", transfer.Lines)
	}
	line := transfer.Lines[0]
	if line.ProductID == nil || *line.ProductID != rig.product || line.SKU != rig.sku || line.Quantity != 4 || line.ReceivedQuantity != nil || line.Shortfall() != 0 {
		t.Errorf("line = %+v, want the product under its SKU, 4 of it, nothing received", line)
	}

	// The number is the next of a sequence, never reused
	second := rig.draft()
	if second.Number == transfer.Number || !transferNumber.MatchString(second.Number) || second.LineCount != 0 {
		t.Errorf("second transfer = %s with %d lines, want its own number and no lines", second.Number, second.LineCount)
	}

	events, err := rig.svc.ListTransferEvents(ctx, transfer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Action != TransferActionCreated || events[0].ActorName == nil || *events[0].ActorName != "Ada Stock" || events[0].AdminID == nil || *events[0].AdminID != admin {
		t.Errorf("events = %+v, want one: created by Ada Stock", events)
	}

	// A draft is a plan: no quantity changed, nothing held, nothing in the ledger, nothing announced
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 10 {
		t.Errorf("source = %g, want 10", got)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.destination); got != 2 {
		t.Errorf("destination = %g, want 2", got)
	}
	if reserved := readReserved(t, rig.conn, rig.item, rig.source); reserved != 0 {
		t.Errorf("reserved at the source = %g, want 0", reserved)
	}
	if n := rig.ledgerRows(rig.item); n != 0 {
		t.Errorf("a draft wrote %d ledger rows", n)
	}
	if seen := rig.sink.drain(t); len(seen) != 0 {
		t.Errorf("a draft fired %d stock events", len(seen))
	}

	// Emptying a closed store is a transfer too
	if _, err := rig.conn.Exec(`UPDATE inventory_locations SET is_active = false WHERE id IN ($1, $2)`, rig.source, rig.destination); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.svc.CreateTransfer(ctx, CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: rig.destination}); err != nil {
		t.Errorf("between two inactive locations: %v, want it saved", err)
	}
}

func TestADraftTransferRefusesWhatItCannotSave(t *testing.T) {
	rig := newTransferRig(t, 10, 0)
	ctx := context.Background()
	one := []TransferLineInput{{ProductID: rig.product, Quantity: 1}}

	for name, tc := range map[string]struct {
		in   CreateTransferInput
		want error
	}{
		"same location":      {CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: rig.source, Lines: one}, ErrTransferSameLocation},
		"zero quantity":      {CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: rig.destination, Lines: []TransferLineInput{{ProductID: rig.product, Quantity: 0}}}, ErrTransferLineQuantity},
		"negative quantity":  {CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: rig.destination, Lines: []TransferLineInput{{ProductID: rig.product, Quantity: -2}}}, ErrTransferLineQuantity},
		"a product twice":    {CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: rig.destination, Lines: []TransferLineInput{{ProductID: rig.product, Quantity: 1}, {ProductID: rig.product, Quantity: 3}}}, ErrTransferDuplicateProduct},
		"no such product":    {CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: rig.destination, Lines: []TransferLineInput{{ProductID: uuid.New(), Quantity: 1}}}, ErrTransferProductNotFound},
		"no such source":     {CreateTransferInput{SourceLocationID: uuid.New(), DestinationLocationID: rig.destination, Lines: one}, ErrLocationNotFound},
		"no such destinaton": {CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: uuid.New(), Lines: one}, ErrLocationNotFound},
	} {
		if _, err := rig.svc.CreateTransfer(ctx, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	if n := rig.transfersNaming(rig.source) + rig.transfersNaming(rig.destination); n != 0 {
		t.Errorf("refused drafts left %d transfers behind", n)
	}
}

func TestADraftTransferCanBeChangedUntilItShips(t *testing.T) {
	rig := newTransferRig(t, 10, 0)
	ctx := context.Background()
	third := seedSecondLocation(t, rig.conn, rig.item, 0)
	rig.owns(third)
	_, other := rig.secondProduct(5)

	draft := rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 4})
	note := "by the Tuesday truck"
	lines := []TransferLineInput{{ProductID: other, Quantity: 2}, {ProductID: rig.product, Quantity: 7}}

	changed, err := rig.svc.UpdateTransfer(ctx, UpdateTransferInput{ID: draft.ID, DestinationLocationID: &third, Note: &note, Lines: &lines})
	if err != nil {
		t.Fatal(err)
	}
	if changed.Number != draft.Number || changed.Status != TransferDraft || changed.SourceLocationID != rig.source || changed.DestinationLocationID != third || changed.Note != note {
		t.Errorf("header = %+v, want the same draft pointed at the third location with its note", changed)
	}
	if len(changed.Lines) != 2 || *changed.Lines[0].ProductID != other || changed.Lines[0].Quantity != 2 || changed.Lines[0].SKU != rig.skuOf(other) ||
		*changed.Lines[1].ProductID != rig.product || changed.Lines[1].Quantity != 7 {
		t.Errorf("lines = %+v, want the two sent, in the order sent", changed.Lines)
	}

	// Fields left out stay as they are
	kept, err := rig.svc.UpdateTransfer(ctx, UpdateTransferInput{ID: draft.ID, SourceLocationID: &rig.destination})
	if err != nil {
		t.Fatal(err)
	}
	if kept.SourceLocationID != rig.destination || kept.DestinationLocationID != third || kept.Note != note || len(kept.Lines) != 2 {
		t.Errorf("after a source-only change = %+v, want everything else kept", kept)
	}

	// A refused save changes nothing
	twice := []TransferLineInput{{ProductID: other, Quantity: 1}, {ProductID: other, Quantity: 1}}
	none := []TransferLineInput{{ProductID: other, Quantity: 0}}
	for name, tc := range map[string]struct {
		in   UpdateTransferInput
		want error
	}{
		"destination onto the source": {UpdateTransferInput{ID: draft.ID, DestinationLocationID: &rig.destination}, ErrTransferSameLocation},
		"a product twice":             {UpdateTransferInput{ID: draft.ID, Lines: &twice}, ErrTransferDuplicateProduct},
		"zero quantity":               {UpdateTransferInput{ID: draft.ID, Lines: &none}, ErrTransferLineQuantity},
		"no such location":            {UpdateTransferInput{ID: draft.ID, SourceLocationID: ptrTo(uuid.New())}, ErrLocationNotFound},
		"no such transfer":            {UpdateTransferInput{ID: uuid.New(), Note: &note}, ErrTransferNotFound},
	} {
		if _, err := rig.svc.UpdateTransfer(ctx, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	after, err := rig.svc.GetTransfer(ctx, draft.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.SourceLocationID != rig.destination || after.DestinationLocationID != third || len(after.Lines) != 2 || after.Lines[1].Quantity != 7 {
		t.Errorf("after refused saves = %+v, want it as the last good save left it", after)
	}

	// Editing is not a step of its life: the timeline still has the one entry
	if events, err := rig.svc.ListTransferEvents(ctx, draft.ID); err != nil || len(events) != 1 {
		t.Errorf("events = %+v, %v - want only created", events, err)
	}

	// A received or cancelled transfer takes no change
	for _, status := range []TransferStatus{TransferReceived, TransferCancelled} {
		if _, err := rig.conn.Exec(`UPDATE inventory_transfers SET status = $2 WHERE id = $1`, draft.ID, status); err != nil {
			t.Fatal(err)
		}
		if _, err := rig.svc.UpdateTransfer(ctx, UpdateTransferInput{ID: draft.ID, Note: &note}); !errors.Is(err, ErrTransferWrongStatus) {
			t.Errorf("a note on a %s transfer: err = %v, want ErrTransferWrongStatus", status, err)
		}
	}
}

func ptrTo[T any](v T) *T { return &v }
