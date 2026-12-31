package inventory

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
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

// What was shipped and did not arrive - zero before receipt. Rounded to the four decimals a quantity is stored with,
// so 10 less 9.7 reads 0.3
func (l TransferLine) Shortfall() float64 {
	if l.ReceivedQuantity == nil {
		return 0
	}
	return math.Round((l.Quantity-*l.ReceivedQuantity)*1e4) / 1e4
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

// What arrived of one line. A line left out of a receipt arrived in full. ShortfallReasonCode and ShortfallNote say why
// less arrived, and are refused on a line that arrived in full - there is no shortfall for them to explain
type ReceiveTransferLine struct {
	LineID              uuid.UUID
	ReceivedQuantity    float64
	ShortfallReasonCode string
	ShortfallNote       string
}

type ReceiveTransferInput struct {
	ID    uuid.UUID
	Lines []ReceiveTransferLine
	Actor Actor
}

// Empty fields don't filter. Each list is "any of these", and the three narrow one another
type TransferFilter struct {
	Statuses               []TransferStatus
	SourceLocationIDs      []uuid.UUID
	DestinationLocationIDs []uuid.UUID
}

var (
	ErrTransferNotFound         = errors.New("stock transfer not found")
	ErrTransferSameLocation     = errors.New("a transfer's source and destination must be different locations")
	ErrTransferLineQuantity     = errors.New("a transfer line's quantity must be greater than zero")
	ErrTransferDuplicateProduct = errors.New("a product can be on a transfer only once")
	ErrTransferProductNotFound  = errors.New("a transfer line names a product that does not exist")
	ErrTransferWrongStatus      = errors.New("the transfer's status does not allow this")
	ErrTransferEmpty            = errors.New("a transfer with no lines can't be shipped")
	// Wrapped with every short line: "TEE-BLUE-M asked 10, available 4; MUG-RED asked 2, available 0"
	ErrTransferInsufficientStock = errors.New("the source location does not have the stock to ship")
	ErrTransferReceivedQuantity  = errors.New("a received quantity must be between zero and the quantity shipped")
	// Wrapped with the transfers' numbers
	ErrTransfersInTransit = errors.New("the inventory mode can't change while stock transfers are in transit")
)

// Flat mode keeps one quantity per product and no locations, so there is nothing for a transfer to move between
func (s *Service) refuseTransferInFlatMode(ctx context.Context) error {
	if s.flatModeEnabled(ctx) {
		return fmt.Errorf("%w - a stock transfer moves stock between locations", ErrFlatModePerLocation)
	}
	return nil
}

// How many transfer numbers a refusal spells out before it counts the rest
const transfersNamedInRefusal = 20

// Stock in transit is in no level and in no item quantity: a mode migration reads one of the two and writes the other,
// so it would carry everything across except what is on a truck - and that stock would be gone when it arrived
func (s *Service) refuseModeChangeWithTransfersInTransit(ctx context.Context) error {
	numbers, err := s.repo.ListTransferNumbersInTransit(ctx)
	if err != nil {
		return err
	}
	if len(numbers) == 0 {
		return nil
	}
	named := numbers
	more := ""
	if len(named) > transfersNamedInRefusal {
		named = named[:transfersNamedInRefusal]
		more = fmt.Sprintf(" and %d more", len(numbers)-transfersNamedInRefusal)
	}
	return fmt.Errorf("%w: receive or cancel %s%s first", ErrTransfersInTransit, strings.Join(named, ", "), more)
}

// Saves a draft. Nothing moves and nothing is held for it - that starts when it ships. Either location may be inactive:
// emptying a closed store is a transfer too
func (s *Service) CreateTransfer(ctx context.Context, input CreateTransferInput) (Transfer, error) {
	if err := s.refuseTransferInFlatMode(ctx); err != nil {
		return Transfer{}, err
	}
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

// Ships a draft: every line's quantity leaves the source at once, so stock on a truck is not sold from the shelf it
// left. It is all or nothing - one line asking for more than the source has free (its quantity minus what orders hold
// there) refuses the whole shipment and names every such line. From here until it is received or cancelled the stock is
// in no level, which is what keeps it unsalable everywhere
func (s *Service) ShipTransfer(ctx context.Context, id uuid.UUID, actor Actor) (Transfer, error) {
	if err := s.refuseTransferInFlatMode(ctx); err != nil {
		return Transfer{}, err
	}
	var changes []cellChange
	err := s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		r := s.repo.WithTx(t)
		transfer, err := r.GetTransferForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if transfer.Status != TransferDraft {
			return fmt.Errorf("%w: only a draft can be shipped, and this transfer is %s", ErrTransferWrongStatus, transfer.Status)
		}
		lines, err := r.ListTransferLines(ctx, id)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			return ErrTransferEmpty
		}
		moves, unstocked, err := lockTransferCells(ctx, r, lines, transfer.SourceLocationID, false)
		if err != nil {
			return err
		}
		short := make(map[uuid.UUID]string, len(lines))
		for _, line := range unstocked {
			short[line.ID] = shortLine(line, 0)
		}
		for _, m := range moves {
			if available := m.level.Quantity - clampReserved(m.level.ReservedQuantity); m.line.Quantity > available {
				short[m.line.ID] = shortLine(m.line, available)
			}
		}
		if len(short) > 0 {
			named := make([]string, 0, len(short))
			for _, line := range lines { // in the transfer's own order, not the locking one
				if msg, ok := short[line.ID]; ok {
					named = append(named, msg)
				}
			}
			return fmt.Errorf("%w: %s", ErrTransferInsufficientStock, strings.Join(named, "; "))
		}
		for _, m := range moves {
			change, err := applyTransferMove(ctx, r, id, m, transfer.SourceLocationID, -m.line.Quantity, ReasonTransferShipped, actor)
			if err != nil {
				return err
			}
			changes = append(changes, change)
		}
		if _, err := r.SetTransferStatus(ctx, id, TransferInTransit); err != nil {
			return err
		}
		return r.InsertTransferEvent(ctx, id, TransferActionShipped, actor)
	})
	if err != nil {
		return Transfer{}, err
	}
	for _, change := range changes {
		s.publishCellChange(ctx, change)
	}
	return s.GetTransfer(ctx, id)
}

// Receives a transfer in transit: what arrived of each line goes onto the destination, creating the level where the
// product was never stocked there. A line that arrived short keeps the difference as its shortfall, with a reason from
// the merchant's list and a note if given - those units are on neither location's shelves, and the transfer is the
// record of where they went. A transfer is received once
func (s *Service) ReceiveTransfer(ctx context.Context, input ReceiveTransferInput) (Transfer, error) {
	if err := s.refuseTransferInFlatMode(ctx); err != nil {
		return Transfer{}, err
	}
	// Before anything is written, so an unknown or switched-off reason receives nothing
	receipts := make(map[uuid.UUID]ReceiveTransferLine, len(input.Lines))
	reasons := map[string]*AdjustmentReason{}
	for _, receipt := range input.Lines {
		if _, twice := receipts[receipt.LineID]; twice {
			return Transfer{}, fmt.Errorf("%w: line %s is given twice", ErrTransferReceivedQuantity, receipt.LineID)
		}
		receipt.ShortfallReasonCode = strings.TrimSpace(receipt.ShortfallReasonCode)
		receipt.ShortfallNote = strings.TrimSpace(receipt.ShortfallNote)
		receipts[receipt.LineID] = receipt
		if _, ok := reasons[receipt.ShortfallReasonCode]; ok || receipt.ShortfallReasonCode == "" {
			continue
		}
		reason, err := s.resolveReason(ctx, receipt.ShortfallReasonCode)
		if err != nil {
			return Transfer{}, err
		}
		reasons[receipt.ShortfallReasonCode] = reason
	}

	var changes []cellChange
	err := s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		r := s.repo.WithTx(t)
		transfer, err := r.GetTransferForUpdate(ctx, input.ID)
		if err != nil {
			return err
		}
		if transfer.Status != TransferInTransit {
			return fmt.Errorf("%w: only a transfer in transit can be received, and this one is %s", ErrTransferWrongStatus, transfer.Status)
		}
		lines, err := r.ListTransferLines(ctx, input.ID)
		if err != nil {
			return err
		}
		onTransfer := make(map[uuid.UUID]bool, len(lines))
		arriving := make([]TransferLine, 0, len(lines))
		for i := range lines {
			line := &lines[i]
			onTransfer[line.ID] = true
			received := line.Quantity
			var reasonID *uuid.UUID
			note := ""
			if receipt, ok := receipts[line.ID]; ok {
				received = receipt.ReceivedQuantity
				if !(received >= 0 && received <= line.Quantity) { // a NaN fails both
					return fmt.Errorf("%w: %s shipped %s", ErrTransferReceivedQuantity, line.SKU, strconv.FormatFloat(line.Quantity, 'f', -1, 64))
				}
				if received == line.Quantity && (receipt.ShortfallReasonCode != "" || receipt.ShortfallNote != "") {
					return fmt.Errorf("%w: %s arrived in full, so it has no shortfall to give a reason or note", ErrTransferReceivedQuantity, line.SKU)
				}
				if reason := reasons[receipt.ShortfallReasonCode]; reason != nil {
					reasonID = &reason.ID
				}
				note = receipt.ShortfallNote
			}
			if err := r.SetTransferLineReceipt(ctx, line.ID, received, reasonID, note); err != nil {
				return err
			}
			if received > 0 {
				line.ReceivedQuantity = &received
				arriving = append(arriving, *line)
			}
		}
		for lineID := range receipts {
			if !onTransfer[lineID] {
				return fmt.Errorf("%w: line %s is not on this transfer", ErrTransferReceivedQuantity, lineID)
			}
		}
		moves, _, err := lockTransferCells(ctx, r, arriving, transfer.DestinationLocationID, true)
		if err != nil {
			return err
		}
		for _, m := range moves {
			change, err := applyTransferMove(ctx, r, input.ID, m, transfer.DestinationLocationID, *m.line.ReceivedQuantity, ReasonTransferReceived, input.Actor)
			if err != nil {
				return err
			}
			changes = append(changes, change)
		}
		if _, err := r.SetTransferStatus(ctx, input.ID, TransferReceived); err != nil {
			return err
		}
		return r.InsertTransferEvent(ctx, input.ID, TransferActionReceived, input.Actor)
	})
	if err != nil {
		return Transfer{}, err
	}
	for _, change := range changes {
		s.publishCellChange(ctx, change)
	}
	return s.GetTransfer(ctx, input.ID)
}

// Calls a transfer off. A draft just closes: it never moved anything. One in transit gives every line's quantity back
// to the source it left, so a truck that turned round strands nothing. A received transfer is history and a cancelled
// one is already cancelled - ErrTransferWrongStatus for both. Unlike the other steps it works in flat mode too: a transfer
// caught in transit by a mode flip has to be closable, and its stock goes back to the level it left
func (s *Service) CancelTransfer(ctx context.Context, id uuid.UUID, actor Actor) (Transfer, error) {
	var changes []cellChange
	err := s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		r := s.repo.WithTx(t)
		transfer, err := r.GetTransferForUpdate(ctx, id)
		if err != nil {
			return err
		}
		switch transfer.Status {
		case TransferDraft:
		case TransferInTransit:
			lines, err := r.ListTransferLines(ctx, id)
			if err != nil {
				return err
			}
			moves, _, err := lockTransferCells(ctx, r, lines, transfer.SourceLocationID, true)
			if err != nil {
				return err
			}
			for _, m := range moves {
				change, err := applyTransferMove(ctx, r, id, m, transfer.SourceLocationID, m.line.Quantity, ReasonTransferCancelled, actor)
				if err != nil {
					return err
				}
				changes = append(changes, change)
			}
		default:
			return fmt.Errorf("%w: a %s transfer can't be cancelled", ErrTransferWrongStatus, transfer.Status)
		}
		if _, err := r.SetTransferStatus(ctx, id, TransferCancelled); err != nil {
			return err
		}
		return r.InsertTransferEvent(ctx, id, TransferActionCancelled, actor)
	})
	if err != nil {
		return Transfer{}, err
	}
	for _, change := range changes {
		s.publishCellChange(ctx, change)
	}
	return s.GetTransfer(ctx, id)
}

// One line that moves stock in a step: its product's inventory item, and that item's cell at the step's location, locked
type transferMove struct {
	line  TransferLine
	item  Item
	level Level
}

// Resolves each line to its inventory item and locks the item's cell at the location, creating an empty one where the
// product was never stocked there. Cells are locked in item order, so two transfers over the same products take their
// locks the same way round and neither deadlocks the other. A line whose product was deleted has nothing left to move
// and is in neither result. A product with no inventory item gets one when createItems says stock is arriving for it,
// and otherwise comes back in unstocked - it has nothing to ship
func lockTransferCells(ctx context.Context, r Repository, lines []TransferLine, locationID uuid.UUID, createItems bool) (moves []transferMove, unstocked []TransferLine, err error) {
	for _, line := range lines {
		if line.ProductID == nil {
			continue
		}
		item, err := r.GetItemByProductID(ctx, *line.ProductID)
		if errors.Is(err, ErrItemNotFound) {
			if !createItems {
				unstocked = append(unstocked, line)
				continue
			}
			item, err = r.CreateItem(ctx, *line.ProductID, true, false, 0)
		}
		if err != nil {
			return nil, nil, err
		}
		moves = append(moves, transferMove{line: line, item: item})
	}
	sort.Slice(moves, func(i, j int) bool { return bytes.Compare(moves[i].item.ID[:], moves[j].item.ID[:]) < 0 })
	// The cells are locked in item order, but an order locks its items first and then cells in its own order - so a transfer takes the item locks too
	itemIDs := make([]uuid.UUID, len(moves))
	for i := range moves {
		itemIDs[i] = moves[i].item.ID
	}
	if err := r.LockItems(ctx, itemIDs); err != nil {
		return nil, nil, err
	}
	for i := range moves {
		if err := r.EnsureLevel(ctx, moves[i].item.ID, locationID); err != nil {
			return nil, nil, err
		}
		if moves[i].level, err = r.GetLevelForUpdate(ctx, moves[i].item.ID, locationID); err != nil {
			return nil, nil, err
		}
	}
	return moves, unstocked, nil
}

// Changes a locked cell by delta and writes the ledger row that says which transfer did it. What comes back is announced
// once the step has committed
func applyTransferMove(ctx context.Context, r Repository, transferID uuid.UUID, m transferMove, locationID uuid.UUID, delta float64, reason Reason, actor Actor) (cellChange, error) {
	level, err := r.AdjustLevelQuantity(ctx, m.item.ID, locationID, delta)
	if err != nil {
		return cellChange{}, err
	}
	if _, err := r.InsertReservation(ctx, Reservation{
		InventoryItemID: m.item.ID,
		LocationID:      locationID,
		QuantityDelta:   delta,
		Reason:          reason,
		TransferID:      &transferID,
		AdminID:         actor.AdminID,
		IntegrationID:   actor.IntegrationID,
	}); err != nil {
		return cellChange{}, err
	}
	return cellChange{
		InventoryItemID: m.item.ID,
		LocationID:      locationID,
		ProductID:       m.item.ProductID,
		Before:          m.level.Quantity,
		After:           level.Quantity,
		Threshold:       m.item.LowStockThreshold,
		Reason:          reason,
		TransferID:      &transferID,
	}, nil
}

// "TEE-BLUE-M asked 10, available 4" - available never reads below zero, whatever an oversold level holds
func shortLine(line TransferLine, available float64) string {
	if available < 0 {
		available = 0
	}
	return fmt.Sprintf("%s asked %s, available %s", line.SKU, strconv.FormatFloat(line.Quantity, 'f', -1, 64), strconv.FormatFloat(available, 'f', -1, 64))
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
		return nil, apperr.Unavailable("inventory: transfers need a product lookup")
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
