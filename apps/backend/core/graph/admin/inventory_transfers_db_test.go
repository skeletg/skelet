package admin

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/inventory"
	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// What wiring's CatalogProductLookup does, without importing wiring into the package it wires
type transferSKUs struct{ cat *catalog.Service }

func (l transferSKUs) GetProductIDBySKU(context.Context, string) (uuid.UUID, error) {
	return uuid.Nil, errors.New("not used")
}

func (l transferSKUs) KitComponents(context.Context, uuid.UUID) ([]inventory.KitComponentRef, error) {
	return nil, nil
}

func (l transferSKUs) ProductSKUs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := l.cat.ListProductRowsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]string, len(rows))
	for id, p := range rows {
		out[id] = p.SKU
	}
	return out, nil
}

// Two products with stock at a source location: one listed on the fixture's channel, one on a channel of its own
type transferAPIRig struct {
	t                   *testing.T
	conn                *sql.DB
	f                   escalationFixture
	r                   *Resolver
	mine, theirs        uuid.UUID // channels
	onMine, onTheirs    uuid.UUID // products
	skuMine, skuTheirs  string
	source, destination uuid.UUID
}

func newTransferAPIRig(t *testing.T) *transferAPIRig {
	t.Helper()
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	queries, tx := db.New(conn), txrunner.New(conn)
	catalogSvc := catalog.NewService(catalog.Deps{Repo: catalog.NewRepository(queries, tx), Tx: tx})
	inventorySvc := inventory.NewService(inventory.NewRepository(queries, tx), tx)
	inventorySvc.SetProductLookup(transferSKUs{catalogSvc})
	rig := &transferAPIRig{t: t, conn: conn, f: f, mine: f.channel, r: &Resolver{AdminSvc: f.svc, InventorySvc: inventorySvc, CatalogSvc: catalogSvc}}

	sfx := uuid.NewString()[:8]
	rig.skuMine, rig.skuTheirs = "TR-MINE-"+sfx, "TR-THEIRS-"+sfx
	var typeID uuid.UUID
	rig.scan(&rig.theirs, `INSERT INTO channels (slug, name, currency_code) VALUES ($1, 'transfer scope', 'EUR') RETURNING id`, "tr-"+sfx)
	rig.scan(&typeID, `INSERT INTO catalog_product_types (slug, name) VALUES ($1, 'transfer fixture') RETURNING id`, "tr-type-"+sfx)
	rig.scan(&rig.source, `INSERT INTO inventory_locations (slug, name) VALUES ($1, 'Central warehouse') RETURNING id`, "tr-src-"+sfx)
	rig.scan(&rig.destination, `INSERT INTO inventory_locations (slug, name) VALUES ($1, 'High street shop') RETURNING id`, "tr-dst-"+sfx)
	for _, p := range []struct {
		id      *uuid.UUID
		sku     string
		channel uuid.UUID
		stock   float64
	}{{&rig.onMine, rig.skuMine, rig.mine, 10}, {&rig.onTheirs, rig.skuTheirs, rig.theirs, 5}} {
		var item uuid.UUID
		rig.scan(p.id, `INSERT INTO catalog_products (product_type_id, sku, url, kind) VALUES ($1, $2, $2, 'simple') RETURNING id`, typeID, p.sku)
		rig.scan(&item, `INSERT INTO inventory_items (product_id, tracked) VALUES ($1, true) RETURNING id`, *p.id)
		rig.exec(`INSERT INTO catalog_product_channel_listings (product_id, channel_id, is_published) VALUES ($1, $2, TRUE)`, *p.id, p.channel)
		rig.exec(`INSERT INTO inventory_levels (inventory_item_id, location_id, quantity) VALUES ($1, $2, $3)`, item, rig.source, p.stock)
	}
	rig.exec(`INSERT INTO catalog_product_content (product_id, locale, name) VALUES ($1, 'en', 'Blue tee')`, rig.onMine)
	t.Cleanup(func() {
		for _, loc := range []uuid.UUID{rig.source, rig.destination} {
			_, _ = conn.Exec(`DELETE FROM inventory_reservations WHERE transfer_id IN (SELECT id FROM inventory_transfers WHERE source_location_id = $1 OR destination_location_id = $1)`, loc)
			_, _ = conn.Exec(`DELETE FROM inventory_transfers WHERE source_location_id = $1 OR destination_location_id = $1`, loc)
		}
		_, _ = conn.Exec(`DELETE FROM catalog_products WHERE id IN ($1, $2)`, rig.onMine, rig.onTheirs)
		_, _ = conn.Exec(`DELETE FROM catalog_product_types WHERE id = $1`, typeID)
		_, _ = conn.Exec(`DELETE FROM inventory_locations WHERE id IN ($1, $2)`, rig.source, rig.destination)
		_, _ = conn.Exec(`DELETE FROM channels WHERE id = $1`, rig.theirs)
	})
	return rig
}

func (r *transferAPIRig) scan(dest any, q string, args ...any) {
	r.t.Helper()
	if err := r.conn.QueryRow(q, args...).Scan(dest); err != nil {
		r.t.Fatalf("%s: %v", q, err)
	}
}

func (r *transferAPIRig) exec(q string, args ...any) {
	r.t.Helper()
	if _, err := r.conn.Exec(q, args...); err != nil {
		r.t.Fatalf("%s: %v", q, err)
	}
}

func (r *transferAPIRig) stock(product, location uuid.UUID) float64 {
	r.t.Helper()
	var qty float64
	err := r.conn.QueryRow(`SELECT l.quantity FROM inventory_levels l JOIN inventory_items i ON i.id = l.inventory_item_id WHERE i.product_id = $1 AND l.location_id = $2`, product, location).Scan(&qty)
	if errors.Is(err, sql.ErrNoRows) {
		return 0
	}
	if err != nil {
		r.t.Fatal(err)
	}
	return qty
}

func (r *transferAPIRig) createInput(lines ...*model.InventoryTransferLineInput) model.CreateInventoryTransferInput {
	return model.CreateInventoryTransferInput{SourceLocationID: r.source.String(), DestinationLocationID: r.destination.String(), Lines: lines}
}

func transferLine(product uuid.UUID, quantity float64) *model.InventoryTransferLineInput {
	return &model.InventoryTransferLineInput{ProductID: product.String(), Quantity: quantity}
}

func apiLineFor(t *testing.T, transfer *model.InventoryTransfer, sku string) *model.InventoryTransferLine {
	t.Helper()
	for _, line := range transfer.Lines {
		if line.Sku == sku {
			return line
		}
	}
	t.Fatalf("no line for %s on %s", sku, transfer.Number)
	return nil
}

func TestTransfersAreReadWithInventoryViewAndWrittenUnderTheStockRule(t *testing.T) {
	rig := newTransferAPIRig(t)
	q, m := &queryResolver{rig.r}, &mutationResolver{rig.r}
	f := rig.f

	// Nobody signed in: every operation refuses before it reads or writes
	anon := context.Background()
	someID := uuid.NewString()
	for name, call := range map[string]func() error{
		"list":   func() error { _, err := q.InventoryTransfers(anon, nil, nil, nil, nil); return err },
		"count":  func() error { _, err := q.InventoryTransfersCount(anon, nil, nil); return err },
		"read":   func() error { _, err := q.InventoryTransfer(anon, someID); return err },
		"create": func() error { _, err := m.CreateInventoryTransfer(anon, rig.createInput()); return err },
		"update": func() error {
			_, err := m.UpdateInventoryTransfer(anon, model.UpdateInventoryTransferInput{ID: someID})
			return err
		},
		"ship": func() error { _, err := m.ShipInventoryTransfer(anon, someID); return err },
		"receive": func() error {
			_, err := m.ReceiveInventoryTransfer(anon, model.ReceiveInventoryTransferInput{ID: someID})
			return err
		},
		"cancel": func() error { _, err := m.CancelInventoryTransfer(anon, someID); return err },
	} {
		if err := call(); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("anonymous %s: err = %v, want ErrUnauthenticated", name, err)
		}
	}

	// inventory.view reads and writes nothing
	_, viewer := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.view"}))
	if _, err := m.CreateInventoryTransfer(viewer, rig.createInput(transferLine(rig.onMine, 1))); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("viewer create: err = %v, want ErrForbidden", err)
	}

	// inventory.manage on one channel reaches the products that channel lists, and no others
	_, scoped := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.manage", ChannelID: &rig.mine}))
	own, err := m.CreateInventoryTransfer(scoped, rig.createInput(transferLine(rig.onMine, 2)))
	if err != nil {
		t.Fatalf("a channel's manager drafting a transfer of that channel's product: %v", err)
	}
	if own.Status != model.InventoryTransferStatusDraft || own.Source.Name != "Central warehouse" || own.Destination.Name != "High street shop" || own.LineCount != 1 || len(own.Lines) != 1 {
		t.Errorf("created = %+v, want a draft between the two locations with its line", own)
	}
	if _, err := m.CreateInventoryTransfer(scoped, rig.createInput(transferLine(rig.onMine, 1), transferLine(rig.onTheirs, 1))); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("drafting a transfer of another channel's product: err = %v, want ErrForbidden", err)
	}
	if _, err := m.UpdateInventoryTransfer(scoped, model.UpdateInventoryTransferInput{ID: own.ID, Lines: []*model.InventoryTransferLineInput{transferLine(rig.onTheirs, 1)}}); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("adding another channel's product to a draft: err = %v, want ErrForbidden", err)
	}

	// A transfer that holds another channel's product is out of that manager's reach at every step
	_, manager := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.view"}, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.manage"}))
	both, err := m.CreateInventoryTransfer(manager, rig.createInput(transferLine(rig.onMine, 4), transferLine(rig.onTheirs, 5)))
	if err != nil {
		t.Fatal(err)
	}
	note := "mine now"
	refusedForScoped := func(when string) {
		t.Helper()
		for name, call := range map[string]func() error{
			"update": func() error {
				_, err := m.UpdateInventoryTransfer(scoped, model.UpdateInventoryTransferInput{ID: both.ID, Note: &note})
				return err
			},
			"ship": func() error { _, err := m.ShipInventoryTransfer(scoped, both.ID); return err },
			"receive": func() error {
				_, err := m.ReceiveInventoryTransfer(scoped, model.ReceiveInventoryTransferInput{ID: both.ID})
				return err
			},
			"cancel": func() error { _, err := m.CancelInventoryTransfer(scoped, both.ID); return err },
		} {
			if err := call(); !errors.Is(err, auth.ErrForbidden) {
				t.Errorf("%s, %s by a manager of one channel: err = %v, want ErrForbidden", when, name, err)
			}
		}
	}
	refusedForScoped("as a draft")
	if got, _ := q.InventoryTransfer(manager, both.ID); got == nil || got.Note != "" || got.Status != model.InventoryTransferStatusDraft || rig.stock(rig.onMine, rig.source) != 10 {
		t.Errorf("after the refusals = %+v with %g at the source, want the draft untouched and 10", got, rig.stock(rig.onMine, rig.source))
	}

	shipped, err := m.ShipInventoryTransfer(manager, both.ID)
	if err != nil || shipped.Status != model.InventoryTransferStatusInTransit || shipped.ShippedAt == nil {
		t.Fatalf("ship by the manager of every channel = %+v, %v", shipped, err)
	}
	if rig.stock(rig.onMine, rig.source) != 6 || rig.stock(rig.onTheirs, rig.source) != 0 {
		t.Errorf("source after shipping = %g and %g, want 6 and 0", rig.stock(rig.onMine, rig.source), rig.stock(rig.onTheirs, rig.source))
	}
	refusedForScoped("in transit")
	if rig.stock(rig.onMine, rig.source) != 6 || rig.stock(rig.onMine, rig.destination) != 0 {
		t.Errorf("a refused receipt or cancel moved stock: source %g, destination %g", rig.stock(rig.onMine, rig.source), rig.stock(rig.onMine, rig.destination))
	}

	// An integration's token works under the same rule, and the timeline names it
	var erp uuid.UUID
	rig.scan(&erp, `INSERT INTO integrations (name, token_hash) VALUES ('ERP sync', $1) RETURNING id`, uuid.NewString())
	t.Cleanup(func() { _, _ = rig.conn.Exec(`DELETE FROM integrations WHERE id = $1`, erp) })
	pinned := auth.WithApiToken(context.Background(), &auth.ApiTokenClaims{TokenID: erp, Name: "ERP sync", Permissions: map[string]struct{}{"inventory.manage": {}}, ChannelID: &rig.mine})
	if _, err := m.ReceiveInventoryTransfer(pinned, model.ReceiveInventoryTransferInput{ID: both.ID}); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("receipt by a token pinned to one channel: err = %v, want ErrForbidden", err)
	}
	token := auth.WithApiToken(context.Background(), &auth.ApiTokenClaims{TokenID: erp, Name: "ERP sync", Permissions: map[string]struct{}{"inventory.manage": {}, "inventory.view": {}}})
	reasonCode, shortNote := "damaged", "two crushed"
	received, err := m.ReceiveInventoryTransfer(token, model.ReceiveInventoryTransferInput{ID: both.ID, Lines: []*model.ReceiveInventoryTransferLineInput{
		{LineID: apiLineFor(t, shipped, rig.skuTheirs).ID, ReceivedQuantity: 3, ShortfallReasonCode: &reasonCode, ShortfallNote: &shortNote},
	}})
	if err != nil {
		t.Fatalf("receipt by an unscoped token: %v", err)
	}
	if received.Status != model.InventoryTransferStatusReceived || rig.stock(rig.onMine, rig.destination) != 4 || rig.stock(rig.onTheirs, rig.destination) != 3 {
		t.Errorf("received = %s with %g and %g at the destination, want RECEIVED, 4 and 3", received.Status, rig.stock(rig.onMine, rig.destination), rig.stock(rig.onTheirs, rig.destination))
	}

	// What a viewer reads back: each line's SKU, name and receipt, and who did what
	read, err := q.InventoryTransfer(viewer, both.ID)
	if err != nil {
		t.Fatal(err)
	}
	full, short := apiLineFor(t, read, rig.skuMine), apiLineFor(t, read, rig.skuTheirs)
	if full.ProductID == nil || *full.ProductID != rig.onMine.String() || full.ProductName == nil || *full.ProductName != "Blue tee" ||
		full.Quantity != 4 || full.ReceivedQuantity == nil || *full.ReceivedQuantity != 4 || full.Shortfall == nil || *full.Shortfall != 0 || full.ShortfallReason != nil {
		t.Errorf("the line that arrived in full = %+v, want Blue tee, 4 of 4, a shortfall of 0", full)
	}
	// No content in any locale: the name is null, the line is not
	if short.ProductID == nil || short.ProductName != nil || short.ReceivedQuantity == nil || *short.ReceivedQuantity != 3 || short.Shortfall == nil || *short.Shortfall != 2 ||
		short.ShortfallReason == nil || short.ShortfallReason.Code != "damaged" || short.ShortfallNote != "two crushed" {
		t.Errorf("the short line = %+v, want no name, 3 of 5, a shortfall of 2 with its reason and note", short)
	}
	events, err := (&inventoryTransferResolver{rig.r}).Events(viewer, read)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 || events[0].Action != model.InventoryTransferActionCreated || events[1].Action != model.InventoryTransferActionShipped || events[2].Action != model.InventoryTransferActionReceived ||
		events[0].ActorName == nil || *events[0].ActorName != "E S" || events[2].ActorName == nil || *events[2].ActorName != "ERP sync" {
		t.Errorf("timeline = %+v, want created and shipped by E S, received by ERP sync", events)
	}

	// The name follows the content locale of the request
	rig.exec(`INSERT INTO locales (code, name, native_name) VALUES ('de', 'German', 'Deutsch') ON CONFLICT (code) DO NOTHING`)
	rig.exec(`INSERT INTO catalog_product_content (product_id, locale, name) VALUES ($1, 'de', 'Blaues T-Shirt')`, rig.onMine)
	german, err := q.InventoryTransfer(locale.WithLocale(viewer, "de"), both.ID)
	if err != nil {
		t.Fatal(err)
	}
	if name := apiLineFor(t, german, rig.skuMine).ProductName; name == nil || *name != "Blaues T-Shirt" {
		t.Errorf("name in de = %v, want Blaues T-Shirt", name)
	}
	if name := apiLineFor(t, german, rig.skuTheirs).ProductName; name != nil {
		t.Errorf("name in de of a product with no content = %q, want null", *name)
	}

	// The list finds it by number and by filter, with a count that matches, and loads lines only when asked
	source := rig.source.String()
	filter := &model.InventoryTransferFilter{Statuses: []model.InventoryTransferStatus{model.InventoryTransferStatusReceived}, SourceLocationIds: []string{source}}
	listed, err := q.InventoryTransfers(viewer, &both.Number, filter, nil, nil)
	if err != nil || len(listed) != 1 || listed[0].ID != both.ID || listed[0].LineCount != 2 || listed[0].Lines != nil {
		t.Fatalf("list = %+v, %v - want the one transfer with a line count and no lines loaded", listed, err)
	}
	if n, err := q.InventoryTransfersCount(viewer, &both.Number, filter); err != nil || n != 1 {
		t.Errorf("count = %d, %v - want 1", n, err)
	}
	drafts := &model.InventoryTransferFilter{Statuses: []model.InventoryTransferStatus{model.InventoryTransferStatusDraft}, SourceLocationIds: []string{source}}
	if rows, err := q.InventoryTransfers(viewer, nil, drafts, nil, nil); err != nil || len(rows) != 1 || rows[0].ID != own.ID {
		t.Errorf("drafts from the source = %+v, %v - want the scoped manager's one", rows, err)
	}
	lazy, err := (&inventoryTransferResolver{rig.r}).Lines(viewer, listed[0])
	if err != nil || len(lazy) != 2 {
		t.Errorf("lines of a list row = %d, %v - want 2", len(lazy), err)
	}

	// A deleted product leaves its line behind, under the SKU it had
	rig.exec(`DELETE FROM catalog_products WHERE id = $1`, rig.onTheirs)
	after, err := q.InventoryTransfer(viewer, both.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gone := apiLineFor(t, after, rig.skuTheirs); len(after.Lines) != 2 || gone.ProductID != nil || gone.ProductName != nil || gone.Quantity != 5 {
		t.Errorf("the deleted product's line = %+v, want it kept with no product id and no name", gone)
	}

	// The scoped manager's own draft was theirs to finish all along
	if cancelled, err := m.CancelInventoryTransfer(scoped, own.ID); err != nil || cancelled.Status != model.InventoryTransferStatusCancelled {
		t.Errorf("cancel of their own draft = %+v, %v", cancelled, err)
	}
	if _, err := q.InventoryTransfer(viewer, uuid.NewString()); !errors.Is(err, inventory.ErrTransferNotFound) {
		t.Errorf("reading a transfer that does not exist: err = %v, want ErrTransferNotFound", err)
	}
}

func TestAProductsStockHistoryAndIncomingStockAreReadWithInventoryView(t *testing.T) {
	rig := newTransferAPIRig(t)
	q, m := &queryResolver{rig.r}, &mutationResolver{rig.r}
	f := rig.f
	product := rig.onMine.String()

	anon := context.Background()
	if _, err := q.ProductStockHistory(anon, product, nil, nil); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("anonymous history: err = %v, want ErrUnauthenticated", err)
	}
	if _, err := q.ProductStockHistoryCount(anon, product); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("anonymous history count: err = %v, want ErrUnauthenticated", err)
	}
	// Seeing the catalog is not seeing its stock
	_, merchandiser := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "catalog.view"}))
	if _, err := q.ProductStockHistory(merchandiser, product, nil, nil); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("history without inventory.view: err = %v, want ErrForbidden", err)
	}
	if _, err := q.ProductStockHistoryCount(merchandiser, product); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("history count without inventory.view: err = %v, want ErrForbidden", err)
	}
	if _, err := q.InventoryTransfers(merchandiser, nil, nil, nil, nil); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("transfers without inventory.view: err = %v, want ErrForbidden", err)
	}

	// An adjustment through a token with a reason, then a transfer shipped by an admin
	var erp uuid.UUID
	rig.scan(&erp, `INSERT INTO integrations (name, token_hash) VALUES ('ERP sync', $1) RETURNING id`, uuid.NewString())
	t.Cleanup(func() { _, _ = rig.conn.Exec(`DELETE FROM integrations WHERE id = $1`, erp) })
	token := auth.WithApiToken(context.Background(), &auth.ApiTokenClaims{TokenID: erp, Name: "ERP sync", Permissions: map[string]struct{}{"inventory.manage": {}}})
	code, note := "received", "PO 4411"
	if _, err := m.AdjustInventoryLevel(token, model.AdjustInventoryLevelInput{ProductID: product, LocationID: rig.source.String(), NewQuantity: 12, ReasonCode: &code, Note: &note}); err != nil {
		t.Fatal(err)
	}
	_, manager := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.view"}, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.manage"}))
	draft, err := m.CreateInventoryTransfer(manager, rig.createInput(transferLine(rig.onMine, 4)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.ShipInventoryTransfer(manager, draft.ID); err != nil {
		t.Fatal(err)
	}

	_, viewer := f.admin(t, f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "inventory.view"}))
	history, err := q.ProductStockHistory(viewer, product, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 2 {
		t.Fatalf("history = %d entries, want the shipment then the adjustment", len(history))
	}
	shipped, adjusted := history[0], history[1]
	if shipped.Kind != model.StockHistoryKindTransferShipped || shipped.QuantityDelta != -4 || shipped.Location.Name != "Central warehouse" || shipped.Reason != nil ||
		shipped.Transfer == nil || shipped.Transfer.ID != draft.ID || shipped.Transfer.Number != draft.Number || shipped.Transfer.Status != model.InventoryTransferStatusInTransit ||
		shipped.Transfer.Destination.Name != "High street shop" || shipped.ActorName == nil || *shipped.ActorName != "E S" {
		t.Errorf("the shipment = %+v (transfer %+v), want -4 at the warehouse under the transfer, by E S", shipped, shipped.Transfer)
	}
	if adjusted.Kind != model.StockHistoryKindAdjustment || adjusted.QuantityDelta != 2 || adjusted.Transfer != nil || adjusted.Note != "PO 4411" ||
		adjusted.Reason == nil || adjusted.Reason.Code != "received" || adjusted.Reason.Name == "" || adjusted.ActorName == nil || *adjusted.ActorName != "ERP sync" {
		t.Errorf("the adjustment = %+v, want +2 under the received reason with its note, by ERP sync", adjusted)
	}
	if n, err := q.ProductStockHistoryCount(viewer, product); err != nil || n != 2 {
		t.Errorf("count = %d, %v - want 2", n, err)
	}
	one, offset := int32(1), int32(1)
	if page, err := q.ProductStockHistory(viewer, product, &one, &offset); err != nil || len(page) != 1 || page[0].ID != adjusted.ID {
		t.Errorf("second page of one = %+v, %v - want the adjustment", page, err)
	}

	// While the transfer is in transit the product's inventory shows what is coming, and where - a location it was never
	// stocked at included
	item, err := q.ProductInventory(viewer, product)
	if err != nil {
		t.Fatal(err)
	}
	if len(item.Incoming) != 1 || item.Incoming[0].Location.ID != rig.destination.String() || item.Incoming[0].Quantity != 4 || len(item.Levels) != 1 {
		t.Errorf("incoming = %+v with %d levels, want 4 on its way to the shop, which has no level yet", item.Incoming, len(item.Levels))
	}
	if _, err := m.ReceiveInventoryTransfer(manager, model.ReceiveInventoryTransferInput{ID: draft.ID}); err != nil {
		t.Fatal(err)
	}
	if item, err = q.ProductInventory(viewer, product); err != nil || len(item.Incoming) != 0 || len(item.Levels) != 2 {
		t.Errorf("after the receipt: incoming = %+v, %d levels, %v - want nothing incoming and a level at each end", item.Incoming, len(item.Levels), err)
	}
	if n, err := q.ProductStockHistoryCount(viewer, product); err != nil || n != 3 {
		t.Errorf("count after the receipt = %d, %v - want 3", n, err)
	}
	// A product that was never stocked has an empty history
	if rows, err := q.ProductStockHistory(viewer, uuid.NewString(), nil, nil); err != nil || len(rows) != 0 {
		t.Errorf("history of an unstocked product = %+v, %v - want empty", rows, err)
	}
}
