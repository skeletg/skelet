package admin

import (
	"context"

	"github.com/google/uuid"
	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/inventory"
	"github.com/skeletg/skelet/apps/backend/core/internal/ptr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

func (r *inventoryTransferResolver) Lines(ctx context.Context, obj *model.InventoryTransfer) ([]*model.InventoryTransferLine, error) {
	if obj.Lines != nil {
		return obj.Lines, nil
	}
	id, err := parseID(obj.ID, "transfer")
	if err != nil {
		return nil, err
	}
	lines, err := r.InventorySvc.ListTransferLines(ctx, id)
	if err != nil {
		return nil, err
	}
	return r.transferLineModels(ctx, lines)
}

func (r *inventoryTransferResolver) Events(ctx context.Context, obj *model.InventoryTransfer) ([]*model.InventoryTransferEvent, error) {
	id, err := parseID(obj.ID, "transfer")
	if err != nil {
		return nil, err
	}
	events, err := r.InventorySvc.ListTransferEvents(ctx, id)
	if err != nil {
		return nil, err
	}
	return transferEventModels(events), nil
}

func (r *mutationResolver) CreateInventoryTransfer(ctx context.Context, input model.CreateInventoryTransferInput) (*model.InventoryTransfer, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.manage"); err != nil {
		return nil, err
	}
	source, err := parseID(input.SourceLocationID, "source location")
	if err != nil {
		return nil, err
	}
	destination, err := parseID(input.DestinationLocationID, "destination location")
	if err != nil {
		return nil, err
	}
	lines, products, err := transferLineInputs(input.Lines)
	if err != nil {
		return nil, err
	}
	if err := r.requireOnProductsChannels(ctx, "inventory.manage", products); err != nil {
		return nil, err
	}
	transfer, err := r.InventorySvc.CreateTransfer(ctx, inventory.CreateTransferInput{
		SourceLocationID:      source,
		DestinationLocationID: destination,
		Note:                  ptr.Deref(input.Note),
		Lines:                 lines,
		Actor:                 transferActor(ctx),
	})
	if err != nil {
		return nil, err
	}
	return r.transferModel(ctx, transfer)
}

func (r *mutationResolver) UpdateInventoryTransfer(ctx context.Context, input model.UpdateInventoryTransferInput) (*model.InventoryTransfer, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.manage"); err != nil {
		return nil, err
	}
	id, err := parseID(input.ID, "transfer")
	if err != nil {
		return nil, err
	}
	update := inventory.UpdateTransferInput{ID: id, Note: input.Note}
	if update.SourceLocationID, err = optionalID(input.SourceLocationID, "source location"); err != nil {
		return nil, err
	}
	if update.DestinationLocationID, err = optionalID(input.DestinationLocationID, "destination location"); err != nil {
		return nil, err
	}
	var adding []uuid.UUID
	if input.Lines != nil { // sent, even empty, replaces the set - left out keeps it
		lines, products, err := transferLineInputs(input.Lines)
		if err != nil {
			return nil, err
		}
		update.Lines, adding = &lines, products
	}
	// The lines it holds as well as the ones sent: replacing a line is a change to that product's transfer too
	if err := r.requireOnTransfer(ctx, id, adding...); err != nil {
		return nil, err
	}
	transfer, err := r.InventorySvc.UpdateTransfer(ctx, update)
	if err != nil {
		return nil, err
	}
	return r.transferModel(ctx, transfer)
}

func (r *mutationResolver) ShipInventoryTransfer(ctx context.Context, id string) (*model.InventoryTransfer, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.manage"); err != nil {
		return nil, err
	}
	transferID, err := parseID(id, "transfer")
	if err != nil {
		return nil, err
	}
	if err := r.requireOnTransfer(ctx, transferID); err != nil {
		return nil, err
	}
	transfer, err := r.InventorySvc.ShipTransfer(ctx, transferID, transferActor(ctx))
	if err != nil {
		return nil, err
	}
	return r.transferModel(ctx, transfer)
}

func (r *mutationResolver) ReceiveInventoryTransfer(ctx context.Context, input model.ReceiveInventoryTransferInput) (*model.InventoryTransfer, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.manage"); err != nil {
		return nil, err
	}
	transferID, err := parseID(input.ID, "transfer")
	if err != nil {
		return nil, err
	}
	receipt := inventory.ReceiveTransferInput{ID: transferID, Actor: transferActor(ctx)}
	for _, line := range input.Lines {
		if line == nil {
			continue
		}
		lineID, err := parseID(line.LineID, "transfer line")
		if err != nil {
			return nil, err
		}
		receipt.Lines = append(receipt.Lines, inventory.ReceiveTransferLine{
			LineID:              lineID,
			ReceivedQuantity:    line.ReceivedQuantity,
			ShortfallReasonCode: ptr.Deref(line.ShortfallReasonCode),
			ShortfallNote:       ptr.Deref(line.ShortfallNote),
		})
	}
	if err := r.requireOnTransfer(ctx, transferID); err != nil {
		return nil, err
	}
	transfer, err := r.InventorySvc.ReceiveTransfer(ctx, receipt)
	if err != nil {
		return nil, err
	}
	return r.transferModel(ctx, transfer)
}

func (r *mutationResolver) CancelInventoryTransfer(ctx context.Context, id string) (*model.InventoryTransfer, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.manage"); err != nil {
		return nil, err
	}
	transferID, err := parseID(id, "transfer")
	if err != nil {
		return nil, err
	}
	if err := r.requireOnTransfer(ctx, transferID); err != nil {
		return nil, err
	}
	transfer, err := r.InventorySvc.CancelTransfer(ctx, transferID, transferActor(ctx))
	if err != nil {
		return nil, err
	}
	return r.transferModel(ctx, transfer)
}

func (r *queryResolver) InventoryTransfers(ctx context.Context, search *string, filter *model.InventoryTransferFilter, limit *int32, offset *int32) ([]*model.InventoryTransfer, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.view"); err != nil {
		return nil, err
	}
	domainFilter, err := inventoryTransferFilter(filter)
	if err != nil {
		return nil, err
	}
	transfers, err := r.InventorySvc.ListTransfers(ctx, ptr.Deref(search), domainFilter, int32Or(limit, 0), int32Or(offset, 0))
	if err != nil {
		return nil, err
	}
	return r.transferModels(ctx, transfers)
}

func (r *queryResolver) InventoryTransfersCount(ctx context.Context, search *string, filter *model.InventoryTransferFilter) (int32, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.view"); err != nil {
		return 0, err
	}
	domainFilter, err := inventoryTransferFilter(filter)
	if err != nil {
		return 0, err
	}
	n, err := r.InventorySvc.CountTransfers(ctx, ptr.Deref(search), domainFilter)
	if err != nil {
		return 0, err
	}
	return int32(n), nil
}

func (r *queryResolver) InventoryTransfer(ctx context.Context, id string) (*model.InventoryTransfer, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "inventory.view"); err != nil {
		return nil, err
	}
	transferID, err := parseID(id, "transfer")
	if err != nil {
		return nil, err
	}
	transfer, err := r.InventorySvc.GetTransfer(ctx, transferID)
	if err != nil {
		return nil, err
	}
	return r.transferModel(ctx, transfer)
}

func (r *Resolver) InventoryTransfer() InventoryTransferResolver {
	return &inventoryTransferResolver{r}
}

type inventoryTransferResolver struct{ *Resolver }
