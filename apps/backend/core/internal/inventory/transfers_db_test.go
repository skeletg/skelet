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

// One ledger row a transfer wrote, as the ledger stores it
type transferLedgerRow struct {
	location    uuid.UUID
	delta       float64
	reason      string
	transfer    uuid.NullUUID
	admin       uuid.NullUUID
	integration uuid.NullUUID
}

func (r *transferRig) ledger(item uuid.UUID) []transferLedgerRow {
	r.t.Helper()
	rows, err := r.conn.Query(`SELECT location_id, quantity_delta, reason, transfer_id, admin_id, integration_id
		FROM inventory_reservations WHERE inventory_item_id = $1 ORDER BY created_at, id`, item)
	if err != nil {
		r.t.Fatal(err)
	}
	defer rows.Close()
	var out []transferLedgerRow
	for rows.Next() {
		var row transferLedgerRow
		if err := rows.Scan(&row.location, &row.delta, &row.reason, &row.transfer, &row.admin, &row.integration); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// A channel that sells from both of the rig's locations
func (r *transferRig) channel() uuid.UUID {
	r.t.Helper()
	channel := someChannel(r.t, r.conn)
	attachLocation(r.t, r.conn, channel, r.source, 1)
	attachLocation(r.t, r.conn, channel, r.destination, 2)
	return channel
}

func (r *transferRig) salable(channel uuid.UUID) float64 {
	r.t.Helper()
	got, err := r.svc.Salable(context.Background(), r.product, channel)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

func (r *transferRig) timeline(transfer uuid.UUID) []TransferAction {
	r.t.Helper()
	events, err := r.svc.ListTransferEvents(context.Background(), transfer)
	if err != nil {
		r.t.Fatal(err)
	}
	out := make([]TransferAction, len(events))
	for i, e := range events {
		out[i] = e.Action
	}
	return out
}

// The stock events of one item, in no promised order across items
func changesFor(seen []*StockChanged, item uuid.UUID) []*StockChanged {
	var out []*StockChanged
	for _, e := range seen {
		if e.InventoryItemID == item {
			out = append(out, e)
		}
	}
	return out
}

func TestShippingATransferTakesItsStockOffTheSourceAtOnce(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	channel := rig.channel()
	admin := rig.admin()
	otherItem, other := rig.secondProduct(5)
	// 10 -> 6 crosses this; the other product ships every unit it has
	if _, err := rig.conn.Exec(`UPDATE inventory_items SET low_stock_threshold = 7 WHERE id = $1`, rig.item); err != nil {
		t.Fatal(err)
	}
	if got := rig.salable(channel); got != 12 {
		t.Fatalf("salable before = %g, want 12", got)
	}
	draft := rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 4}, TransferLineInput{ProductID: other, Quantity: 5})

	shipped, err := rig.svc.ShipTransfer(ctx, draft.ID, Actor{AdminID: &admin})
	if err != nil {
		t.Fatal(err)
	}
	if shipped.Status != TransferInTransit || shipped.ShippedAt == nil || shipped.ReceivedAt != nil || shipped.CancelledAt != nil || len(shipped.Lines) != 2 {
		t.Errorf("shipped = %+v, want it in transit with its shipping date and both lines", shipped)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 6 {
		t.Errorf("source = %g, want 6", got)
	}
	if got := levelQuantity(t, rig.conn, otherItem, rig.source); got != 0 {
		t.Errorf("the other product at the source = %g, want 0", got)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.destination); got != 2 {
		t.Errorf("destination = %g, want it untouched at 2 until the transfer is received", got)
	}
	// In transit is in no level: the channel that sells from both ends has four fewer to sell
	if got := rig.salable(channel); got != 8 {
		t.Errorf("salable in transit = %g, want 8", got)
	}

	for item, want := range map[uuid.UUID]float64{rig.item: -4, otherItem: -5} {
		rows := rig.ledger(item)
		if len(rows) != 1 {
			t.Fatalf("ledger rows = %+v, want one per line", rows)
		}
		row := rows[0]
		if row.location != rig.source || row.delta != want || row.reason != string(ReasonTransferShipped) || row.transfer.UUID != draft.ID || row.admin.UUID != admin || row.integration.Valid {
			t.Errorf("ledger row = %+v, want %g off the source under this transfer, by the admin", row, want)
		}
	}
	// A movement is not a hold
	if reserved := readReserved(t, rig.conn, rig.item, rig.source); reserved != 0 {
		t.Errorf("reserved at the source = %g, want 0", reserved)
	}
	if got := rig.timeline(draft.ID); len(got) != 2 || got[1] != TransferActionShipped {
		t.Errorf("timeline = %v, want created then shipped", got)
	}

	seen := rig.sink.drain(t)
	if len(seen) != 2 {
		t.Fatalf("stock.changed fired %d times, want once per line", len(seen))
	}
	mine, theirs := changesFor(seen, rig.item), changesFor(seen, otherItem)
	if len(mine) != 1 || mine[0].Reason != ReasonTransferShipped || mine[0].TransferID == nil || *mine[0].TransferID != draft.ID ||
		mine[0].LocationID != rig.source || mine[0].ProductID != rig.product || mine[0].Before != 10 || mine[0].After != 6 || mine[0].Delta != -4 || mine[0].AdjustmentReason != nil {
		t.Errorf("event = %+v, want 10 -> 6 at the source under transfer_shipped with the transfer's id", mine)
	}
	if len(theirs) != 1 || theirs[0].ProductID != other || theirs[0].Before != 5 || theirs[0].After != 0 {
		t.Errorf("the other product's event = %+v, want 5 -> 0", theirs)
	}
	if rig.sink.counts(EventStockLow) != 1 || rig.sink.counts(EventStockOut) != 1 {
		t.Errorf("stock_low fired %d and stock_out %d times, want one each", rig.sink.counts(EventStockLow), rig.sink.counts(EventStockOut))
	}

	// Shipped once: a second ship moves nothing
	if _, err := rig.svc.ShipTransfer(ctx, draft.ID, Actor{AdminID: &admin}); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("second ship: err = %v, want ErrTransferWrongStatus", err)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 6 || len(rig.ledger(rig.item)) != 1 {
		t.Errorf("after a refused second ship: source = %g with %d ledger rows, want 6 and 1", got, len(rig.ledger(rig.item)))
	}

	// On the truck its note can still change, and nothing else
	note := "left at 14:00"
	lines := []TransferLineInput{{ProductID: rig.product, Quantity: 1}}
	noted, err := rig.svc.UpdateTransfer(ctx, UpdateTransferInput{ID: draft.ID, Note: &note})
	if err != nil || noted.Note != note || noted.Status != TransferInTransit {
		t.Errorf("a note in transit = %+v, %v - want it saved", noted, err)
	}
	for name, in := range map[string]UpdateTransferInput{
		"lines":       {ID: draft.ID, Lines: &lines},
		"source":      {ID: draft.ID, SourceLocationID: &rig.destination},
		"destination": {ID: draft.ID, DestinationLocationID: &rig.source},
	} {
		if _, err := rig.svc.UpdateTransfer(ctx, in); !errors.Is(err, ErrTransferWrongStatus) {
			t.Errorf("changing the %s in transit: err = %v, want ErrTransferWrongStatus", name, err)
		}
	}
	if after, err := rig.svc.GetTransfer(ctx, draft.ID); err != nil || len(after.Lines) != 2 || after.SourceLocationID != rig.source || after.DestinationLocationID != rig.destination {
		t.Errorf("after refused edits = %+v, %v - want its locations and lines as shipped", after, err)
	}
}

func TestATransferTheSourceCannotCoverShipsNothing(t *testing.T) {
	rig := newTransferRig(t, 10, 0)
	ctx := context.Background()
	otherItem, other := rig.secondProduct(5)
	// A product that was never stocked anywhere: it has no inventory item at all
	unstockedItem, unstocked := rig.secondProduct(0)
	if _, err := rig.conn.Exec(`DELETE FROM inventory_items WHERE id = $1`, unstockedItem); err != nil {
		t.Fatal(err)
	}
	// Three of the ten are held for orders, so seven are free to leave
	if _, err := rig.conn.Exec(`UPDATE inventory_levels SET reserved_quantity = 3 WHERE inventory_item_id = $1 AND location_id = $2`, rig.item, rig.source); err != nil {
		t.Fatal(err)
	}

	empty := rig.draft()
	if _, err := rig.svc.ShipTransfer(ctx, empty.ID, Actor{}); !errors.Is(err, ErrTransferEmpty) {
		t.Errorf("an empty draft: err = %v, want ErrTransferEmpty", err)
	}

	draft := rig.draft(
		TransferLineInput{ProductID: rig.product, Quantity: 8},
		TransferLineInput{ProductID: other, Quantity: 5},
		TransferLineInput{ProductID: unstocked, Quantity: 1.5},
	)
	_, err := rig.svc.ShipTransfer(ctx, draft.ID, Actor{})
	if !errors.Is(err, ErrTransferInsufficientStock) {
		t.Fatalf("err = %v, want ErrTransferInsufficientStock", err)
	}
	// Every short line is named, in the transfer's order, and the line that could have shipped is not
	want := ErrTransferInsufficientStock.Error() + ": " + rig.sku + " asked 8, available 7; " + rig.skuOf(unstocked) + " asked 1.5, available 0"
	if err.Error() != want {
		t.Errorf("message = %q\n   want %q", err.Error(), want)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 10 {
		t.Errorf("source = %g, want 10", got)
	}
	if got := levelQuantity(t, rig.conn, otherItem, rig.source); got != 5 {
		t.Errorf("the line that had enough still moved: %g, want 5", got)
	}
	if n := rig.ledgerRows(rig.item) + rig.ledgerRows(otherItem); n != 0 {
		t.Errorf("a refused shipment wrote %d ledger rows", n)
	}
	if after, err := rig.svc.GetTransfer(ctx, draft.ID); err != nil || after.Status != TransferDraft || after.ShippedAt != nil {
		t.Errorf("after a refused shipment = %+v, %v - want it still a draft", after, err)
	}
	if got := rig.timeline(draft.ID); len(got) != 1 {
		t.Errorf("timeline = %v, want only created", got)
	}
	if seen := rig.sink.drain(t); len(seen) != 0 {
		t.Errorf("a refused shipment fired %d stock events", len(seen))
	}

	// Exactly what is free ships
	exact := []TransferLineInput{{ProductID: rig.product, Quantity: 7}, {ProductID: other, Quantity: 5}}
	if _, err := rig.svc.UpdateTransfer(ctx, UpdateTransferInput{ID: draft.ID, Lines: &exact}); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.svc.ShipTransfer(ctx, draft.ID, Actor{}); err != nil {
		t.Fatalf("shipping exactly what is free: %v", err)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 3 {
		t.Errorf("source = %g, want the 3 that orders hold", got)
	}
}

func (r *transferRig) integration(name string) uuid.UUID {
	r.t.Helper()
	var id uuid.UUID
	if err := r.conn.QueryRow(`INSERT INTO integrations (name, token_hash) VALUES ($1, $2) RETURNING id`, name, uuid.NewString()).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { _, _ = r.conn.Exec(`DELETE FROM integrations WHERE id = $1`, id) })
	return id
}

// A draft of these lines, shipped
func (r *transferRig) shipped(lines ...TransferLineInput) Transfer {
	r.t.Helper()
	transfer, err := r.svc.ShipTransfer(context.Background(), r.draft(lines...).ID, Actor{})
	if err != nil {
		r.t.Fatalf("ship transfer: %v", err)
	}
	return transfer
}

func lineFor(t *testing.T, transfer Transfer, sku string) TransferLine {
	t.Helper()
	for _, line := range transfer.Lines {
		if line.SKU == sku {
			return line
		}
	}
	t.Fatalf("no line for %s on %s", sku, transfer.Number)
	return TransferLine{}
}

func TestReceivingATransferPutsWhatArrivedOnTheDestination(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	channel := rig.channel()
	erp := rig.integration("ERP sync")
	reason := seedReason(t, rig.svc, true)
	// Never stocked at the destination: it has no level there until the transfer arrives
	otherItem, other := rig.secondProduct(5)
	otherSKU := rig.skuOf(other)
	// One unit at the destination is held for an order throughout
	addReservation(t, rig.conn, rig.item, rig.destination, -1, ReasonOrderPlaced)
	recompute(t, rig.conn)
	if got := rig.salable(channel); got != 11 {
		t.Fatalf("salable before = %g, want 11", got)
	}

	transfer := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 4}, TransferLineInput{ProductID: other, Quantity: 5})
	before := len(rig.sink.drain(t))
	if got := levelQuantity(t, rig.conn, otherItem, rig.destination); got != -1 {
		t.Fatalf("the other product already has a level at the destination: %g", got)
	}

	// The first line is left out, so it arrived in full; two of the second did not arrive
	received, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{
		ID:    transfer.ID,
		Lines: []ReceiveTransferLine{{LineID: lineFor(t, transfer, otherSKU).ID, ReceivedQuantity: 3, ShortfallReasonCode: " " + reason.Code, ShortfallNote: " two crushed "}},
		Actor: Actor{IntegrationID: &erp},
	})
	if err != nil {
		t.Fatal(err)
	}
	if received.Status != TransferReceived || received.ReceivedAt == nil || received.ShippedAt == nil || received.CancelledAt != nil {
		t.Errorf("received = %+v, want it received with both dates", received)
	}
	full, short := lineFor(t, received, rig.sku), lineFor(t, received, otherSKU)
	if full.ReceivedQuantity == nil || *full.ReceivedQuantity != 4 || full.Shortfall() != 0 || full.ShortfallReasonID != nil || full.ShortfallNote != "" {
		t.Errorf("the line left out = %+v, want all 4 received and no shortfall", full)
	}
	if short.ReceivedQuantity == nil || *short.ReceivedQuantity != 3 || short.Shortfall() != 2 || short.ShortfallReasonID == nil || *short.ShortfallReasonID != reason.ID || short.ShortfallNote != "two crushed" {
		t.Errorf("the short line = %+v, want 3 received, 2 short, with its reason and note", short)
	}

	if got := levelQuantity(t, rig.conn, rig.item, rig.destination); got != 6 {
		t.Errorf("destination = %g, want 6", got)
	}
	if got := levelQuantity(t, rig.conn, otherItem, rig.destination); got != 3 {
		t.Errorf("the other product at the destination = %g, want a new level holding 3", got)
	}
	// The source gave its stock up when the transfer shipped, and the shortfall goes back to neither end
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 6 {
		t.Errorf("source = %g, want 6", got)
	}
	if got := levelQuantity(t, rig.conn, otherItem, rig.source); got != 0 {
		t.Errorf("the other product at the source = %g, want 0", got)
	}
	if got := rig.salable(channel); got != 11 {
		t.Errorf("salable after a full receipt = %g, want the 11 there were", got)
	}

	for item, want := range map[uuid.UUID]float64{rig.item: 4, otherItem: 3} {
		var arrived []transferLedgerRow
		for _, row := range rig.ledger(item) {
			if row.reason == string(ReasonTransferReceived) {
				arrived = append(arrived, row)
			}
		}
		if len(arrived) != 1 || arrived[0].location != rig.destination || arrived[0].delta != want || arrived[0].transfer.UUID != transfer.ID || arrived[0].integration.UUID != erp || arrived[0].admin.Valid {
			t.Errorf("transfer_received rows = %+v, want one: +%g at the destination under this transfer, by the integration", arrived, want)
		}
	}
	// The order's hold is where it was, by the counter and by the ledger
	if got := readReserved(t, rig.conn, rig.item, rig.destination); got != 1 {
		t.Errorf("reserved at the destination = %g, want 1", got)
	}
	recompute(t, rig.conn)
	if got := readReserved(t, rig.conn, rig.item, rig.destination); got != 1 {
		t.Errorf("reserved at the destination after a reconcile = %g, want 1", got)
	}
	if got := readReserved(t, rig.conn, rig.item, rig.source); got != 0 {
		t.Errorf("reserved at the source after a reconcile = %g, want 0", got)
	}

	events, err := rig.svc.ListTransferEvents(ctx, transfer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[2].Action != TransferActionReceived || events[2].ActorName == nil || *events[2].ActorName != "ERP sync" || events[2].IntegrationID == nil {
		t.Errorf("timeline = %+v, want created, shipped, then received by ERP sync", events)
	}
	seen := rig.sink.drain(t)[before:]
	mine := changesFor(seen, rig.item)
	if len(seen) != 2 || len(mine) != 1 || mine[0].Reason != ReasonTransferReceived || mine[0].TransferID == nil || *mine[0].TransferID != transfer.ID ||
		mine[0].LocationID != rig.destination || mine[0].Before != 2 || mine[0].After != 6 || mine[0].Delta != 4 {
		t.Errorf("events = %d, this product's = %+v - want one per line, 2 -> 6 at the destination under transfer_received", len(seen), mine)
	}

	// Received once
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: transfer.ID}); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("second receipt: err = %v, want ErrTransferWrongStatus", err)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.destination); got != 6 {
		t.Errorf("destination after a refused second receipt = %g, want 6", got)
	}
	// A reason a shortfall names is in use, like one an adjustment names
	if err := rig.svc.DeleteAdjustmentReason(ctx, reason.ID); !errors.Is(err, ErrReasonInUse) {
		t.Errorf("delete of the shortfall's reason: err = %v, want ErrReasonInUse", err)
	}
}

func TestAReceiptThatDoesNotAddUpReceivesNothing(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	inactive := seedReason(t, rig.svc, false)
	transfer := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 4})
	line := transfer.Lines[0].ID
	before := len(rig.sink.drain(t))

	for name, tc := range map[string]struct {
		lines []ReceiveTransferLine
		want  error
	}{
		"below zero":               {[]ReceiveTransferLine{{LineID: line, ReceivedQuantity: -1}}, ErrTransferReceivedQuantity},
		"more than shipped":        {[]ReceiveTransferLine{{LineID: line, ReceivedQuantity: 4.5}}, ErrTransferReceivedQuantity},
		"a line of another":        {[]ReceiveTransferLine{{LineID: uuid.New(), ReceivedQuantity: 1}}, ErrTransferReceivedQuantity},
		"a line twice":             {[]ReceiveTransferLine{{LineID: line, ReceivedQuantity: 1}, {LineID: line, ReceivedQuantity: 2}}, ErrTransferReceivedQuantity},
		"a note with no shortfall": {[]ReceiveTransferLine{{LineID: line, ReceivedQuantity: 4, ShortfallNote: "all fine"}}, ErrTransferReceivedQuantity},
		"an unknown reason":        {[]ReceiveTransferLine{{LineID: line, ReceivedQuantity: 1, ShortfallReasonCode: "no-such-" + uuid.NewString()[:8]}}, ErrReasonUnknown},
		"a reason switched off":    {[]ReceiveTransferLine{{LineID: line, ReceivedQuantity: 1, ShortfallReasonCode: inactive.Code}}, ErrReasonUnknown},
	} {
		if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: transfer.ID, Lines: tc.lines}); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	after, err := rig.svc.GetTransfer(ctx, transfer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != TransferInTransit || after.ReceivedAt != nil || after.Lines[0].ReceivedQuantity != nil {
		t.Errorf("after refused receipts = %+v, want it still in transit with nothing received", after)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.destination); got != 2 || len(rig.ledger(rig.item)) != 1 {
		t.Errorf("destination = %g with %d ledger rows, want 2 and the one row of the shipment", got, len(rig.ledger(rig.item)))
	}
	if seen := rig.sink.drain(t)[before:]; len(seen) != 0 {
		t.Errorf("refused receipts fired %d stock events", len(seen))
	}

	// Only a transfer in transit is received
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 1}).ID}); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("receiving a draft: err = %v, want ErrTransferWrongStatus", err)
	}
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: uuid.New()}); !errors.Is(err, ErrTransferNotFound) {
		t.Errorf("receiving nothing: err = %v, want ErrTransferNotFound", err)
	}

	// None of it arrived: the transfer is still received, and all four are its shortfall
	lost, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: transfer.ID, Lines: []ReceiveTransferLine{{LineID: line, ReceivedQuantity: 0, ShortfallNote: "truck stolen"}}})
	if err != nil {
		t.Fatal(err)
	}
	if lost.Status != TransferReceived || *lost.Lines[0].ReceivedQuantity != 0 || lost.Lines[0].Shortfall() != 4 || lost.Lines[0].ShortfallReasonID != nil || lost.Lines[0].ShortfallNote != "truck stolen" {
		t.Errorf("a receipt of nothing = %+v, want received with a shortfall of 4, a note and no reason", lost)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.destination); got != 2 || len(rig.ledger(rig.item)) != 1 {
		t.Errorf("destination = %g with %d ledger rows, want nothing added and no row for a line that moved nothing", got, len(rig.ledger(rig.item)))
	}
	if seen := rig.sink.drain(t)[before:]; len(seen) != 0 {
		t.Errorf("a receipt of nothing fired %d stock events", len(seen))
	}
}

func TestALineWhoseProductWasDeletedStaysAndMovesNothing(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	_, gone := rig.secondProduct(5)
	goneSKU := rig.skuOf(gone)
	transfer := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 4}, TransferLineInput{ProductID: gone, Quantity: 5})
	before := len(rig.sink.drain(t))

	if _, err := rig.conn.Exec(`DELETE FROM catalog_products WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}
	inTransit, err := rig.svc.GetTransfer(ctx, transfer.ID)
	if err != nil {
		t.Fatal(err)
	}
	if line := lineFor(t, inTransit, goneSKU); len(inTransit.Lines) != 2 || line.ProductID != nil || line.Quantity != 5 {
		t.Errorf("the deleted product's line = %+v, want it kept under its SKU with no product", line)
	}

	received, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: transfer.ID})
	if err != nil {
		t.Fatalf("receiving a transfer with a deleted product: %v", err)
	}
	if line := lineFor(t, received, goneSKU); received.Status != TransferReceived || line.ReceivedQuantity == nil || *line.ReceivedQuantity != 5 {
		t.Errorf("received = %s, the deleted product's line = %+v - want the transfer received and the line marked", received.Status, line)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.destination); got != 6 {
		t.Errorf("the product that still exists at the destination = %g, want 6", got)
	}
	var orphans int
	if err := rig.conn.QueryRow(`SELECT count(*) FROM inventory_items WHERE product_id = $1`, gone).Scan(&orphans); err != nil || orphans != 0 {
		t.Errorf("the deleted product has %d inventory items (%v), want none made for it", orphans, err)
	}
	if seen := rig.sink.drain(t)[before:]; len(seen) != 1 || seen[0].ProductID != rig.product {
		t.Errorf("stock events = %+v, want one, for the product that still exists", seen)
	}
}

func TestCancellingADraftMovesNothing(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	admin := rig.admin()
	draft := rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 4})

	cancelled, err := rig.svc.CancelTransfer(ctx, draft.ID, Actor{AdminID: &admin})
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != TransferCancelled || cancelled.CancelledAt == nil || cancelled.ShippedAt != nil || len(cancelled.Lines) != 1 {
		t.Errorf("cancelled = %+v, want it cancelled, never shipped, its line kept", cancelled)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 10 || rig.ledgerRows(rig.item) != 0 {
		t.Errorf("source = %g with %d ledger rows, want 10 and none", got, rig.ledgerRows(rig.item))
	}
	if seen := rig.sink.drain(t); len(seen) != 0 {
		t.Errorf("cancelling a draft fired %d stock events", len(seen))
	}
	events, err := rig.svc.ListTransferEvents(ctx, draft.ID)
	if err != nil || len(events) != 2 || events[1].Action != TransferActionCancelled || events[1].ActorName == nil || *events[1].ActorName != "Ada Stock" {
		t.Errorf("timeline = %+v, %v - want created, then cancelled by Ada Stock", events, err)
	}

	// Cancelled is final: it can't be cancelled again, shipped, received or edited
	if _, err := rig.svc.CancelTransfer(ctx, draft.ID, Actor{}); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("second cancel: err = %v, want ErrTransferWrongStatus", err)
	}
	if _, err := rig.svc.ShipTransfer(ctx, draft.ID, Actor{}); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("shipping a cancelled transfer: err = %v, want ErrTransferWrongStatus", err)
	}
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: draft.ID}); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("receiving a cancelled transfer: err = %v, want ErrTransferWrongStatus", err)
	}
	if _, err := rig.svc.CancelTransfer(ctx, uuid.New(), Actor{}); !errors.Is(err, ErrTransferNotFound) {
		t.Errorf("cancelling nothing: err = %v, want ErrTransferNotFound", err)
	}
}

func TestCancellingATransferInTransitReturnsItsStockToTheSource(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	channel := rig.channel()
	admin := rig.admin()
	otherItem, other := rig.secondProduct(5)
	// Two at the source are held for an order throughout
	addReservation(t, rig.conn, rig.item, rig.source, -2, ReasonOrderPlaced)
	recompute(t, rig.conn)
	transfer := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 4}, TransferLineInput{ProductID: other, Quantity: 5})
	before := len(rig.sink.drain(t))
	if got := rig.salable(channel); got != 6 {
		t.Fatalf("salable in transit = %g, want 6", got)
	}

	cancelled, err := rig.svc.CancelTransfer(ctx, transfer.ID, Actor{AdminID: &admin})
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != TransferCancelled || cancelled.CancelledAt == nil || cancelled.ShippedAt == nil || cancelled.ReceivedAt != nil {
		t.Errorf("cancelled = %+v, want it cancelled, with the date it had shipped", cancelled)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 10 {
		t.Errorf("source = %g, want the 10 it started with", got)
	}
	if got := levelQuantity(t, rig.conn, otherItem, rig.source); got != 5 {
		t.Errorf("the other product at the source = %g, want 5", got)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.destination); got != 2 {
		t.Errorf("destination = %g, want it untouched at 2", got)
	}
	if got := rig.salable(channel); got != 10 {
		t.Errorf("salable after the cancel = %g, want 10", got)
	}

	for item, want := range map[uuid.UUID]float64{rig.item: 4, otherItem: 5} {
		rows := rig.ledger(item)
		last := rows[len(rows)-1]
		if last.reason != string(ReasonTransferCancelled) || last.location != rig.source || last.delta != want || last.transfer.UUID != transfer.ID || last.admin.UUID != admin {
			t.Errorf("last ledger row = %+v, want +%g back at the source under transfer_cancelled, by the admin", last, want)
		}
	}
	// Shipped then returned nets to nothing, and neither row is a hold
	if got := readReserved(t, rig.conn, rig.item, rig.source); got != 2 {
		t.Errorf("reserved at the source = %g, want 2", got)
	}
	recompute(t, rig.conn)
	if got := readReserved(t, rig.conn, rig.item, rig.source); got != 2 {
		t.Errorf("reserved at the source after a reconcile = %g, want 2", got)
	}

	if got := rig.timeline(transfer.ID); len(got) != 3 || got[2] != TransferActionCancelled {
		t.Errorf("timeline = %v, want created, shipped, cancelled", got)
	}
	seen := rig.sink.drain(t)[before:]
	mine := changesFor(seen, rig.item)
	if len(seen) != 2 || len(mine) != 1 || mine[0].Reason != ReasonTransferCancelled || mine[0].TransferID == nil || *mine[0].TransferID != transfer.ID ||
		mine[0].LocationID != rig.source || mine[0].Before != 6 || mine[0].After != 10 {
		t.Errorf("events = %d, this product's = %+v - want one per line, 6 -> 10 at the source under transfer_cancelled", len(seen), mine)
	}

	// Returned once
	if _, err := rig.svc.CancelTransfer(ctx, transfer.ID, Actor{}); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("second cancel: err = %v, want ErrTransferWrongStatus", err)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 10 {
		t.Errorf("source after a refused second cancel = %g, want 10", got)
	}
}

func TestAReceivedTransferCannotBeCancelled(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	transfer := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 4})
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: transfer.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.svc.CancelTransfer(ctx, transfer.ID, Actor{}); !errors.Is(err, ErrTransferWrongStatus) {
		t.Errorf("err = %v, want ErrTransferWrongStatus", err)
	}
	if source, destination := levelQuantity(t, rig.conn, rig.item, rig.source), levelQuantity(t, rig.conn, rig.item, rig.destination); source != 6 || destination != 6 {
		t.Errorf("source %g, destination %g - want 6 and 6, as the receipt left them", source, destination)
	}
	if after, err := rig.svc.GetTransfer(ctx, transfer.ID); err != nil || after.Status != TransferReceived || after.CancelledAt != nil {
		t.Errorf("after = %+v, %v - want it still received", after, err)
	}
}

// Its transfers would lose an end, and a finished transfer is the only record of where that stock went
func TestALocationATransferNamesCannotBeDeleted(t *testing.T) {
	rig := newTransferRig(t, 0, 0) // nothing on either shelf: the transfer is the only thing in the way
	ctx := context.Background()
	bystander := seedSecondLocation(t, rig.conn, rig.item, 0)
	draft := rig.draft()

	for name, location := range map[string]uuid.UUID{"source": rig.source, "destination": rig.destination} {
		if err := rig.svc.DeleteLocation(ctx, location); !errors.Is(err, ErrLocationInUse) {
			t.Errorf("deleting the %s of a draft: err = %v, want ErrLocationInUse", name, err)
		}
	}
	// Any status: a cancelled transfer still says where stock was meant to go
	if _, err := rig.svc.CancelTransfer(ctx, draft.ID, Actor{}); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.DeleteLocation(ctx, rig.source); !errors.Is(err, ErrLocationInUse) {
		t.Errorf("deleting the source of a cancelled transfer: err = %v, want ErrLocationInUse", err)
	}
	if n := rig.transfersNaming(rig.source); n != 1 {
		t.Errorf("transfers naming the source = %d, want the one still there", n)
	}
	// A location no transfer names goes as it always did
	if err := rig.svc.DeleteLocation(ctx, bystander); err != nil {
		t.Errorf("deleting a location on no transfer: %v", err)
	}
}

func TestFlatModeRefusesTransfersButStillListsAndCancelsThem(t *testing.T) {
	rig := newTransferRig(t, 10, 2)
	ctx := context.Background()
	inTransit := rig.shipped(TransferLineInput{ProductID: rig.product, Quantity: 4})
	draft := rig.draft(TransferLineInput{ProductID: rig.product, Quantity: 1})

	rig.svc.SetFlatModeToggle(toggle(true))
	if _, err := rig.svc.CreateTransfer(ctx, CreateTransferInput{SourceLocationID: rig.source, DestinationLocationID: rig.destination}); !errors.Is(err, ErrFlatModePerLocation) {
		t.Errorf("create in flat mode: err = %v, want ErrFlatModePerLocation", err)
	}
	if _, err := rig.svc.ShipTransfer(ctx, draft.ID, Actor{}); !errors.Is(err, ErrFlatModePerLocation) {
		t.Errorf("ship in flat mode: err = %v, want ErrFlatModePerLocation", err)
	}
	if _, err := rig.svc.ReceiveTransfer(ctx, ReceiveTransferInput{ID: inTransit.ID}); !errors.Is(err, ErrFlatModePerLocation) {
		t.Errorf("receive in flat mode: err = %v, want ErrFlatModePerLocation", err)
	}
	if source, destination := levelQuantity(t, rig.conn, rig.item, rig.source), levelQuantity(t, rig.conn, rig.item, rig.destination); source != 6 || destination != 2 {
		t.Errorf("source %g, destination %g after the refusals - want 6 and 2", source, destination)
	}

	// What is already there can still be read
	listed, err := rig.svc.ListTransfers(ctx, "", TransferFilter{SourceLocationIDs: []uuid.UUID{rig.source}}, 10, 0)
	if err != nil || len(listed) != 2 {
		t.Errorf("list in flat mode = %v, %v - want both transfers", transferIDs(listed), err)
	}
	if got, err := rig.svc.GetTransfer(ctx, inTransit.ID); err != nil || got.Status != TransferInTransit {
		t.Errorf("read in flat mode = %+v, %v", got, err)
	}

	// And closed: one caught in transit by a mode flip gives its stock back to the level it left
	if got, err := rig.svc.CancelTransfer(ctx, inTransit.ID, Actor{}); err != nil || got.Status != TransferCancelled {
		t.Errorf("cancel in transit, in flat mode = %+v, %v - want it cancelled", got, err)
	}
	if got := levelQuantity(t, rig.conn, rig.item, rig.source); got != 10 {
		t.Errorf("source after the cancel = %g, want 10", got)
	}
	if got, err := rig.svc.CancelTransfer(ctx, draft.ID, Actor{}); err != nil || got.Status != TransferCancelled {
		t.Errorf("cancel of a draft in flat mode = %+v, %v - want it cancelled", got, err)
	}
}
