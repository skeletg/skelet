package inventory

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// One change to a product's stock that a person or an integration made: a manual adjustment, or a transfer's movement
// at one of its two locations. Reason says which - manual_adjustment or one of the three transfer reasons. An order's
// holds are not history in this sense and never appear
type StockHistoryEntry struct {
	ID            uuid.UUID
	CreatedAt     time.Time
	LocationID    uuid.UUID
	QuantityDelta float64
	Reason        Reason
	// The merchant's reason on an adjustment that was given one - nil on every adjustment made before reasons existed
	AdjustmentReasonID *uuid.UUID
	// The transfer behind a transfer movement
	TransferID    *uuid.UUID
	Note          string
	AdminID       *uuid.UUID
	IntegrationID *uuid.UUID
	// Read live: the admin, or the integration whose token made the change - nil when the row names neither, or the one
	// it names is deleted
	ActorName *string
}

// Stock on its way to a location: the sum of the lines of the transfers in transit to it
type Incoming struct {
	LocationID uuid.UUID
	Quantity   float64
}

// A product's adjustments and transfer movements, newest first, a page at a time. A product that was never stocked has
// no inventory item and so no history - an empty page, not an error
func (s *Service) StockHistory(ctx context.Context, productID uuid.UUID, limit, offset int32) ([]StockHistoryEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	item, err := s.repo.GetItemByProductID(ctx, productID)
	if errors.Is(err, ErrItemNotFound) {
		return []StockHistoryEntry{}, nil
	}
	if err != nil {
		return nil, err
	}
	return s.repo.ListStockHistory(ctx, item.ID, limit, offset)
}

// How many entries StockHistory has for the product, whatever the page
func (s *Service) CountStockHistory(ctx context.Context, productID uuid.UUID) (int64, error) {
	item, err := s.repo.GetItemByProductID(ctx, productID)
	if errors.Is(err, ErrItemNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return s.repo.CountStockHistory(ctx, item.ID)
}

// What is in transit to each location for a product. Nothing stores it: it is read off the transfers every time, so it
// cannot drift from them
func (s *Service) IncomingForProduct(ctx context.Context, productID uuid.UUID) ([]Incoming, error) {
	return s.repo.ListIncomingForProduct(ctx, productID)
}

// Transfers by id, each with its line count and no lines - for a page of history that names several
func (s *Service) GetTransfersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Transfer, error) {
	return s.repo.GetTransfersByIDs(ctx, ids)
}
