package inventory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Where a transfer is on its way from one location to another. A draft has moved nothing; in transit its stock has left
// the source and sits in no level; received and cancelled are final
type TransferStatus string

const (
	TransferDraft     TransferStatus = "draft"
	TransferInTransit TransferStatus = "in_transit"
	TransferReceived  TransferStatus = "received"
	TransferCancelled TransferStatus = "cancelled"
)

func (s TransferStatus) Valid() bool {
	switch s {
	case TransferDraft, TransferInTransit, TransferReceived, TransferCancelled:
		return true
	}
	return false
}

// A step of a transfer's life, as its timeline records it
type TransferAction string

const (
	TransferActionCreated   TransferAction = "created"
	TransferActionShipped   TransferAction = "shipped"
	TransferActionReceived  TransferAction = "received"
	TransferActionCancelled TransferAction = "cancelled"
)

// A move of products from one location to another. Lines is filled by GetTransfer only; LineCount always
type Transfer struct {
	ID                    uuid.UUID
	Number                string
	SourceLocationID      uuid.UUID
	DestinationLocationID uuid.UUID
	Status                TransferStatus
	Note                  string
	ShippedAt             *time.Time
	ReceivedAt            *time.Time
	CancelledAt           *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
	LineCount             int
	Lines                 []TransferLine
}

// One product and how much of it moves. SKU is the product's when the line was saved, and what is left to show once
// the product is deleted and ProductID goes nil. ReceivedQuantity is nil until the transfer is received
type TransferLine struct {
	ID                uuid.UUID
	TransferID        uuid.UUID
	ProductID         *uuid.UUID
	SKU               string
	Quantity          float64
	ReceivedQuantity  *float64
	ShortfallReasonID *uuid.UUID
	ShortfallNote     string
	Position          int32
}

// What was shipped and did not arrive - zero before receipt
func (l TransferLine) Shortfall() float64 {
	if l.ReceivedQuantity == nil {
		return 0
	}
	return l.Quantity - *l.ReceivedQuantity
}

// Who a stock step is recorded against: an admin, or the integration whose token made the call - both nil for a caller
// that is neither
type Actor struct {
	AdminID       *uuid.UUID
	IntegrationID *uuid.UUID
}

// One entry of a transfer's timeline. ActorName is read live, nil once the admin or integration is deleted
type TransferEvent struct {
	Action        TransferAction
	At            time.Time
	AdminID       *uuid.UUID
	IntegrationID *uuid.UUID
	ActorName     *string
}

type TransferLineInput struct {
	ProductID uuid.UUID
	Quantity  float64
}

type CreateTransferInput struct {
	SourceLocationID      uuid.UUID
	DestinationLocationID uuid.UUID
	Note                  string
	Lines                 []TransferLineInput
	Actor                 Actor
}

// Nil leaves a field as it is. Lines, when sent, replaces the whole set - a draft is saved in one write. A transfer in
// transit takes a Note and nothing else
type UpdateTransferInput struct {
	ID                    uuid.UUID
	SourceLocationID      *uuid.UUID
	DestinationLocationID *uuid.UUID
	Note                  *string
	Lines                 *[]TransferLineInput
}

// Empty fields don't filter
type TransferFilter struct {
	Statuses              []TransferStatus
	SourceLocationID      *uuid.UUID
	DestinationLocationID *uuid.UUID
}

var (
	ErrTransferNotFound         = errors.New("stock transfer not found")
	ErrTransferSameLocation     = errors.New("a transfer's source and destination must be different locations")
	ErrTransferLineQuantity     = errors.New("a transfer line's quantity must be greater than zero")
	ErrTransferDuplicateProduct = errors.New("a product can be on a transfer only once")
	ErrTransferProductNotFound  = errors.New("a transfer line names a product that does not exist")
	ErrTransferWrongStatus      = errors.New("the transfer's status does not allow this")
)

// Saves a draft. Nothing moves and nothing is held for it - that starts when it ships. Either location may be inactive:
// emptying a closed store is a transfer too
func (s *Service) CreateTransfer(ctx context.Context, input CreateTransferInput) (Transfer, error) {
	if input.SourceLocationID == input.DestinationLocationID {
		return Transfer{}, ErrTransferSameLocation
	}
	lines, err := s.transferLines(ctx, input.Lines)
	if err != nil {
		return Transfer{}, err
	}
	var id uuid.UUID
	err = s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		r := s.repo.WithTx(t)
		for _, locationID := range []uuid.UUID{input.SourceLocationID, input.DestinationLocationID} {
			if _, err := r.GetLocationByID(ctx, locationID); err != nil {
				return err
			}
		}
		created, err := r.CreateTransfer(ctx, input.SourceLocationID, input.DestinationLocationID, strings.TrimSpace(input.Note))
		if err != nil {
			return err
		}
		id = created.ID
		if err := r.ReplaceTransferLines(ctx, id, lines); err != nil {
			return err
		}
		return r.InsertTransferEvent(ctx, id, TransferActionCreated, input.Actor)
	})
	if err != nil {
		return Transfer{}, err
	}
	return s.GetTransfer(ctx, id)
}

// Changes a draft, or the note of a transfer in transit. Locations and lines are fixed once it ships, and a received or
// cancelled transfer takes no change at all - ErrTransferWrongStatus for both
func (s *Service) UpdateTransfer(ctx context.Context, input UpdateTransferInput) (Transfer, error) {
	var lines []TransferLine
	if input.Lines != nil {
		var err error
		if lines, err = s.transferLines(ctx, *input.Lines); err != nil {
			return Transfer{}, err
		}
	}
	err := s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		r := s.repo.WithTx(t)
		current, err := r.GetTransferForUpdate(ctx, input.ID)
		if err != nil {
			return err
		}
		switch current.Status {
		case TransferDraft:
		case TransferInTransit:
			if input.SourceLocationID != nil || input.DestinationLocationID != nil || input.Lines != nil {
				return fmt.Errorf("%w: a transfer in transit keeps its locations and lines, only its note can change", ErrTransferWrongStatus)
			}
		default:
			return fmt.Errorf("%w: a %s transfer can't be changed", ErrTransferWrongStatus, current.Status)
		}
		source, destination, note := current.SourceLocationID, current.DestinationLocationID, current.Note
		if input.SourceLocationID != nil {
			source = *input.SourceLocationID
		}
		if input.DestinationLocationID != nil {
			destination = *input.DestinationLocationID
		}
		if input.Note != nil {
			note = strings.TrimSpace(*input.Note)
		}
		if source == destination {
			return ErrTransferSameLocation
		}
		for _, locationID := range []uuid.UUID{source, destination} {
			if locationID == current.SourceLocationID || locationID == current.DestinationLocationID {
				continue // already on the transfer, so it exists
			}
			if _, err := r.GetLocationByID(ctx, locationID); err != nil {
				return err
			}
		}
		if _, err := r.UpdateTransferHeader(ctx, input.ID, source, destination, note); err != nil {
			return err
		}
		if input.Lines != nil {
			return r.ReplaceTransferLines(ctx, input.ID, lines)
		}
		return nil
	})
	if err != nil {
		return Transfer{}, err
	}
	return s.GetTransfer(ctx, input.ID)
}

// The transfer with its lines, in the order they were saved
func (s *Service) GetTransfer(ctx context.Context, id uuid.UUID) (Transfer, error) {
	transfer, err := s.repo.GetTransfer(ctx, id)
	if err != nil {
		return Transfer{}, err
	}
	if transfer.Lines, err = s.repo.ListTransferLines(ctx, id); err != nil {
		return Transfer{}, err
	}
	transfer.LineCount = len(transfer.Lines)
	return transfer, nil
}

func (s *Service) ListTransferLines(ctx context.Context, transferID uuid.UUID) ([]TransferLine, error) {
	return s.repo.ListTransferLines(ctx, transferID)
}

// Who created, shipped, received or cancelled a transfer and when, oldest first
func (s *Service) ListTransferEvents(ctx context.Context, transferID uuid.UUID) ([]TransferEvent, error) {
	return s.repo.ListTransferEvents(ctx, transferID)
}

// A page of transfers, newest first, each with its LineCount and no Lines. Search matches the number
func (s *Service) ListTransfers(ctx context.Context, search string, filter TransferFilter, limit, offset int32) ([]Transfer, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	if offset < 0 {
		offset = 0
	}
	if err := validateTransferFilter(filter); err != nil {
		return nil, err
	}
	return s.repo.ListTransfers(ctx, strings.TrimSpace(search), filter, limit, offset)
}

// How many transfers the same search and filter match, whatever the page
func (s *Service) CountTransfers(ctx context.Context, search string, filter TransferFilter) (int64, error) {
	if err := validateTransferFilter(filter); err != nil {
		return 0, err
	}
	return s.repo.CountTransfers(ctx, strings.TrimSpace(search), filter)
}

func validateTransferFilter(filter TransferFilter) error {
	for _, status := range filter.Statuses {
		if !status.Valid() {
			return fmt.Errorf("%w: unknown status %q", ErrTransferWrongStatus, status)
		}
	}
	return nil
}

// Checks a draft's lines and reads each product's SKU onto its line. The order sent is the order kept
func (s *Service) transferLines(ctx context.Context, inputs []TransferLineInput) ([]TransferLine, error) {
	if len(inputs) == 0 {
		return nil, nil
	}
	seen := make(map[uuid.UUID]bool, len(inputs))
	ids := make([]uuid.UUID, len(inputs))
	for i, in := range inputs {
		if !(in.Quantity > 0) { // written this way round so a NaN is refused too
			return nil, ErrTransferLineQuantity
		}
		if seen[in.ProductID] {
			return nil, ErrTransferDuplicateProduct
		}
		seen[in.ProductID] = true
		ids[i] = in.ProductID
	}
	if s.products == nil {
		return nil, errors.New("inventory: transfers need a product lookup")
	}
	skus, err := s.products.ProductSKUs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read transfer line products: %w", err)
	}
	lines := make([]TransferLine, len(inputs))
	for i, in := range inputs {
		sku, ok := skus[in.ProductID]
		if !ok {
			return nil, fmt.Errorf("%w: %s", ErrTransferProductNotFound, in.ProductID)
		}
		productID := in.ProductID
		lines[i] = TransferLine{ProductID: &productID, SKU: sku, Quantity: in.Quantity, Position: int32(i)}
	}
	return lines, nil
}
