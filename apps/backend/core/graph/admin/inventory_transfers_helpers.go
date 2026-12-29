package admin

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/inventory"
	"github.com/skeletg/skelet/apps/backend/core/internal/ptr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// The stock write rule over several products at once: the permission, then that permission on every channel listing
// each product - what adjustInventoryLevel asks for its one. An actor who holds it on every channel is answered before
// any listing is read, which is most callers and every unscoped token
func (r *Resolver) requireOnProductsChannels(ctx context.Context, slug string, productIDs []uuid.UUID) error {
	if err := auth.RequirePermission(ctx, r.AdminSvc, slug); err != nil {
		return err
	}
	if r.requireGlobal(ctx, slug) == nil {
		return nil
	}
	for _, id := range productIDs {
		if err := r.requireOnProductChannels(ctx, slug, id); err != nil {
			return err
		}
	}
	return nil
}

// The gate of every step taken on a transfer that exists: inventory.manage, and the stock write rule for each product
// the transfer holds plus any the call would add. The permission comes first, so a caller without it learns nothing
// about which transfers exist
func (r *Resolver) requireOnTransfer(ctx context.Context, transferID uuid.UUID, adding ...uuid.UUID) error {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.manage"); err != nil {
		return err
	}
	lines, err := r.InventorySvc.ListTransferLines(ctx, transferID)
	if err != nil {
		return err
	}
	products := adding
	for _, line := range lines {
		if line.ProductID != nil { // a deleted product is on no channel, and its line moves no stock
			products = append(products, *line.ProductID)
		}
	}
	return r.requireOnProductsChannels(ctx, "inventory.manage", products)
}

func transferActor(ctx context.Context) inventory.Actor {
	adminID, integrationID := stockActor(ctx)
	return inventory.Actor{AdminID: adminID, IntegrationID: integrationID}
}

func transferLineInputs(lines []*model.InventoryTransferLineInput) ([]inventory.TransferLineInput, []uuid.UUID, error) {
	out := make([]inventory.TransferLineInput, 0, len(lines))
	products := make([]uuid.UUID, 0, len(lines))
	for _, line := range lines {
		if line == nil {
			continue
		}
		productID, err := parseID(line.ProductID, "product")
		if err != nil {
			return nil, nil, err
		}
		out = append(out, inventory.TransferLineInput{ProductID: productID, Quantity: line.Quantity})
		products = append(products, productID)
	}
	return out, products, nil
}

func optionalID(id *string, entity string) (*uuid.UUID, error) {
	if id == nil {
		return nil, nil
	}
	parsed, err := parseID(*id, entity)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func inventoryTransferFilter(filter *model.InventoryTransferFilter) (inventory.TransferFilter, error) {
	var out inventory.TransferFilter
	if filter == nil {
		return out, nil
	}
	for _, status := range filter.Statuses {
		out.Statuses = append(out.Statuses, inventory.TransferStatus(strings.ToLower(string(status))))
	}
	for _, id := range filter.SourceLocationIds {
		parsed, err := parseID(id, "source location")
		if err != nil {
			return out, err
		}
		out.SourceLocationIDs = append(out.SourceLocationIDs, parsed)
	}
	for _, id := range filter.DestinationLocationIds {
		parsed, err := parseID(id, "destination location")
		if err != nil {
			return out, err
		}
		out.DestinationLocationIDs = append(out.DestinationLocationIDs, parsed)
	}
	return out, nil
}

// Maps transfers with their two locations, read once for the whole page. Lines are mapped where the domain row carries
// them - a transfer read on its own, or returned by a mutation - and left to the field resolver otherwise
func (r *Resolver) transferModels(ctx context.Context, transfers []inventory.Transfer) ([]*model.InventoryTransfer, error) {
	ids := make([]uuid.UUID, 0, len(transfers)*2)
	for _, t := range transfers {
		ids = append(ids, t.SourceLocationID, t.DestinationLocationID)
	}
	locations, err := r.InventorySvc.GetLocationsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*model.InventoryTransfer, len(transfers))
	for i, t := range transfers {
		m := &model.InventoryTransfer{
			ID:          t.ID.String(),
			Number:      t.Number,
			Status:      model.InventoryTransferStatus(strings.ToUpper(string(t.Status))),
			Source:      toInventoryLocationModel(locations[t.SourceLocationID]),
			Destination: toInventoryLocationModel(locations[t.DestinationLocationID]),
			Note:        t.Note,
			LineCount:   int32(t.LineCount),
			CreatedAt:   t.CreatedAt,
			ShippedAt:   t.ShippedAt,
			ReceivedAt:  t.ReceivedAt,
			CancelledAt: t.CancelledAt,
			UpdatedAt:   t.UpdatedAt,
		}
		if t.Lines != nil {
			if m.Lines, err = r.transferLineModels(ctx, t.Lines); err != nil {
				return nil, err
			}
		}
		out[i] = m
	}
	return out, nil
}

func (r *Resolver) transferModel(ctx context.Context, transfer inventory.Transfer) (*model.InventoryTransfer, error) {
	if transfer.Lines == nil {
		transfer.Lines = []inventory.TransferLine{} // read whole: no lines is an answer, not something left to load
	}
	out, err := r.transferModels(ctx, []inventory.Transfer{transfer})
	if err != nil {
		return nil, err
	}
	return out[0], nil
}

// A line shows its product's id and name, never the Product itself: that type is catalog.view's to hand out, and a
// transfer is read with inventory.view. The name follows the request's content locale with the default-locale fallback
// every product list uses
func (r *Resolver) transferLineModels(ctx context.Context, lines []inventory.TransferLine) ([]*model.InventoryTransferLine, error) {
	products := make([]uuid.UUID, 0, len(lines))
	reasons := map[uuid.UUID]*model.InventoryAdjustmentReason{}
	for _, line := range lines {
		if line.ProductID != nil {
			products = append(products, *line.ProductID)
		}
		if line.ShortfallReasonID == nil {
			continue
		}
		if _, ok := reasons[*line.ShortfallReasonID]; ok {
			continue
		}
		reason, err := r.InventorySvc.GetAdjustmentReason(ctx, *line.ShortfallReasonID)
		if err != nil {
			return nil, err
		}
		reasons[reason.ID] = toAdjustmentReasonModel(reason)
	}
	content, err := r.CatalogSvc.LoadProductsContent(ctx, products, r.activeLocale(ctx))
	if err != nil {
		return nil, err
	}
	out := make([]*model.InventoryTransferLine, len(lines))
	for i, line := range lines {
		m := &model.InventoryTransferLine{
			ID:               line.ID.String(),
			Sku:              line.SKU,
			Quantity:         line.Quantity,
			ReceivedQuantity: line.ReceivedQuantity,
			ShortfallNote:    line.ShortfallNote,
		}
		if line.ProductID != nil {
			productID := line.ProductID.String()
			m.ProductID = &productID
			m.ProductName = ptr.NonZero(content[*line.ProductID].Name)
		}
		if line.ReceivedQuantity != nil {
			shortfall := line.Shortfall() // zero is an answer here: it arrived in full
			m.Shortfall = &shortfall
		}
		if line.ShortfallReasonID != nil {
			m.ShortfallReason = reasons[*line.ShortfallReasonID]
		}
		out[i] = m
	}
	return out, nil
}

func transferEventModels(events []inventory.TransferEvent) []*model.InventoryTransferEvent {
	out := make([]*model.InventoryTransferEvent, len(events))
	for i, e := range events {
		out[i] = &model.InventoryTransferEvent{
			Action:    model.InventoryTransferAction(strings.ToUpper(string(e.Action))),
			At:        e.At,
			ActorName: e.ActorName,
		}
	}
	return out
}
