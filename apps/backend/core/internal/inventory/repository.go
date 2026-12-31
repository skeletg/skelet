package inventory

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	pgdb "github.com/skeletg/skelet/apps/backend/core/internal/db"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/db/sqlnull"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

type postgresRepository struct {
	queries *db.Queries
	tx      *txrunner.Manager
}

// NewRepository builds a postgres-backed inventory repository
func NewRepository(queries *db.Queries, txMgr *txrunner.Manager) Repository {
	return &postgresRepository{queries: queries, tx: txMgr}
}

func (r *postgresRepository) WithTx(t *sql.Tx) Repository {
	return &postgresRepository{queries: r.queries.WithTx(t), tx: r.tx}
}

// ==================== Locations ====================

func (r *postgresRepository) CreateLocation(ctx context.Context, input CreateLocationInput) (Location, error) {
	hours := input.Hours
	if len(hours) == 0 {
		hours = json.RawMessage(`{}`)
	}
	row, err := r.queries.CreateInventoryLocation(ctx, db.CreateInventoryLocationParams{
		PickupEnabled:      input.PickupEnabled,
		PickupInstructions: input.PickupInstructions,
		StorefrontVisible:  input.StorefrontVisible,
		Slug:               input.Slug,
		Name:               input.Name,
		IsActive:           input.IsActive,
		Line1:              input.Line1,
		Line2:              input.Line2,
		City:               input.City,
		Region:             input.Region,
		PostalCode:         input.PostalCode,
		CountryCode:        sqlnull.StringValueNonEmpty(input.CountryCode),
		Latitude:           floatToNullString(input.Latitude),
		Longitude:          floatToNullString(input.Longitude),
		Type:               input.Type,
		Timezone:           input.Timezone,
		Hours:              hours,
		Email:              input.Email,
		Phone:              input.Phone,
		ContactName:        input.ContactName,
		ExternalReference:  input.ExternalReference,
		Metadata:           metadataToJSON(input.Metadata),
	})
	if err != nil {
		if isUniqueViolation(err) {
			return Location{}, ErrLocationSlugTaken
		}
		if isRetailAccessViolation(err) {
			return Location{}, ErrRetailLocationRequired
		}
		return Location{}, fmt.Errorf("create location: %w", err)
	}
	return toLocation(row), nil
}

func (r *postgresRepository) GetLocationByID(ctx context.Context, id uuid.UUID) (Location, error) {
	row, err := r.queries.GetInventoryLocationByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Location{}, ErrLocationNotFound
		}
		return Location{}, fmt.Errorf("get location: %w", err)
	}
	return toLocation(row), nil
}

func (r *postgresRepository) GetLocationBySlug(ctx context.Context, slug string) (Location, error) {
	row, err := r.queries.GetInventoryLocationBySlug(ctx, slug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Location{}, ErrLocationNotFound
		}
		return Location{}, fmt.Errorf("get location by slug: %w", err)
	}
	return toLocation(row), nil
}

func (r *postgresRepository) ListLocations(ctx context.Context) ([]Location, error) {
	rows, err := r.queries.ListInventoryLocations(ctx)
	if err != nil {
		return nil, fmt.Errorf("list locations: %w", err)
	}
	out := make([]Location, len(rows))
	for i, row := range rows {
		out[i] = toLocation(row)
	}
	return out, nil
}

func (r *postgresRepository) ListLocationsByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Location, error) {
	if len(ids) == 0 {
		return map[uuid.UUID]Location{}, nil
	}
	rows, err := r.queries.ListInventoryLocationsByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list locations by ids: %w", err)
	}
	out := make(map[uuid.UUID]Location, len(rows))
	for _, row := range rows {
		out[row.ID] = toLocation(row)
	}
	return out, nil
}

func (r *postgresRepository) UpdateLocation(ctx context.Context, input UpdateLocationInput) (Location, error) {
	current, err := r.queries.GetInventoryLocationByID(ctx, input.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Location{}, ErrLocationNotFound
		}
		return Location{}, fmt.Errorf("load location: %w", err)
	}

	name := current.Name
	if input.Name != nil {
		name = *input.Name
	}
	isActive := current.IsActive
	if input.IsActive != nil {
		isActive = *input.IsActive
	}
	typ := current.Type
	if input.Type != nil {
		typ = *input.Type
	}
	line1 := current.Line1
	if input.Line1 != nil {
		line1 = *input.Line1
	}
	line2 := current.Line2
	if input.Line2 != nil {
		line2 = *input.Line2
	}
	city := current.City
	if input.City != nil {
		city = *input.City
	}
	region := current.Region
	if input.Region != nil {
		region = *input.Region
	}
	postalCode := current.PostalCode
	if input.PostalCode != nil {
		postalCode = *input.PostalCode
	}
	countryCode := current.CountryCode
	if input.CountryCode != nil {
		countryCode = sqlnull.StringValueNonEmpty(*input.CountryCode)
	}
	latitude := current.Latitude
	longitude := current.Longitude
	if input.ClearCoords {
		latitude = sql.NullString{}
		longitude = sql.NullString{}
	} else {
		if input.Latitude != nil {
			latitude = floatToNullString(input.Latitude)
		}
		if input.Longitude != nil {
			longitude = floatToNullString(input.Longitude)
		}
	}
	timezone := current.Timezone
	if input.Timezone != nil {
		timezone = *input.Timezone
	}
	hours := current.Hours
	if input.Hours != nil {
		raw := *input.Hours
		if len(raw) == 0 {
			raw = json.RawMessage(`{}`)
		}
		hours = raw
	}
	email := current.Email
	if input.Email != nil {
		email = *input.Email
	}
	phone := current.Phone
	if input.Phone != nil {
		phone = *input.Phone
	}
	contactName := current.ContactName
	if input.ContactName != nil {
		contactName = *input.ContactName
	}
	externalReference := current.ExternalReference
	if input.ExternalReference != nil {
		externalReference = *input.ExternalReference
	}
	metadata := current.Metadata
	if input.Metadata != nil {
		metadata = metadataToJSON(*input.Metadata)
	}

	visible := current.StorefrontVisible
	if input.StorefrontVisible != nil {
		visible = *input.StorefrontVisible
	}
	row, err := r.queries.UpdateInventoryLocation(ctx, db.UpdateInventoryLocationParams{
		PickupEnabled:      locationFilterBool(input.PickupEnabled),
		PickupInstructions: optionalLocationText(input.PickupInstructions),
		StorefrontVisible:  visible,
		ID:                 input.ID,
		Name:               name,
		IsActive:           isActive,
		Line1:              line1,
		Line2:              line2,
		City:               city,
		Region:             region,
		PostalCode:         postalCode,
		CountryCode:        countryCode,
		Latitude:           latitude,
		Longitude:          longitude,
		Type:               typ,
		Timezone:           timezone,
		Hours:              hours,
		Email:              email,
		Phone:              phone,
		ContactName:        contactName,
		ExternalReference:  externalReference,
		Metadata:           metadata,
	})
	if err != nil {
		if isRetailAccessViolation(err) {
			return Location{}, ErrRetailLocationRequired
		}
		return Location{}, fmt.Errorf("update location: %w", err)
	}
	return toLocation(row), nil
}

func (r *postgresRepository) DeleteLocation(ctx context.Context, id uuid.UUID) error {
	if err := r.queries.DeleteInventoryLocation(ctx, id); err != nil {
		return fmt.Errorf("delete location: %w", err)
	}
	return nil
}

// ==================== Junction ====================

func (r *postgresRepository) ListChannelLocations(ctx context.Context, channelID uuid.UUID) ([]Location, error) {
	rows, err := r.queries.ListChannelLocations(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list channel locations: %w", err)
	}
	out := make([]Location, len(rows))
	for i, row := range rows {
		out[i] = Location{
			ID:                 row.ID,
			Slug:               row.Slug,
			Name:               row.Name,
			StorefrontVisible:  row.StorefrontVisible,
			IsActive:           row.IsActive,
			Type:               row.Type,
			Line1:              row.Line1,
			Line2:              row.Line2,
			City:               row.City,
			Region:             row.Region,
			PostalCode:         row.PostalCode,
			CountryCode:        row.CountryCode.String,
			Latitude:           nullStringToFloat(row.Latitude),
			Longitude:          nullStringToFloat(row.Longitude),
			Timezone:           row.Timezone,
			Hours:              row.Hours,
			Email:              row.Email,
			Phone:              row.Phone,
			ContactName:        row.ContactName,
			ExternalReference:  row.ExternalReference,
			Metadata:           metadataFromJSON(row.Metadata),
			PickupEnabled:      row.PickupEnabled,
			PickupInstructions: row.PickupInstructions,
			CreatedAt:          row.CreatedAt,
			UpdatedAt:          row.UpdatedAt,
			Priority:           row.Priority,
		}
	}
	return out, nil
}

// SetChannelLocations atomically replaces the entire assignment list for
// one channel (delete + insert in a single tx)
func (r *postgresRepository) SetChannelLocations(ctx context.Context, channelID uuid.UUID, assignments []LocationAssignment) error {
	return r.tx.InTransaction(ctx, func(t *sql.Tx) error {
		q := r.queries.WithTx(t)
		if err := q.DeleteChannelLocations(ctx, channelID); err != nil {
			return fmt.Errorf("clear assignments: %w", err)
		}
		for _, a := range assignments {
			if err := q.InsertChannelLocation(ctx, db.InsertChannelLocationParams{
				ChannelID:  channelID,
				LocationID: a.LocationID,
				Priority:   a.Priority,
			}); err != nil {
				return fmt.Errorf("insert assignment: %w", err)
			}
		}
		return nil
	})
}

func (r *postgresRepository) ListChannelIDsForLocation(ctx context.Context, locationID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.queries.ListChannelIDsForLocation(ctx, locationID)
	if err != nil {
		return nil, fmt.Errorf("list channels for location: %w", err)
	}
	return ids, nil
}

func (r *postgresRepository) ListProductIDsStockedAt(ctx context.Context, locationIDs []uuid.UUID) ([]uuid.UUID, error) {
	ids, err := r.queries.ListProductIDsStockedAtLocations(ctx, locationIDs)
	if err != nil {
		return nil, fmt.Errorf("list products stocked at locations: %w", err)
	}
	return ids, nil
}

// ==================== Items ====================

func (r *postgresRepository) CreateItem(ctx context.Context, productID uuid.UUID, tracked, backorderable bool, lowStock float64) (Item, error) {
	row, err := r.queries.CreateInventoryItem(ctx, db.CreateInventoryItemParams{
		ProductID:         productID,
		Tracked:           tracked,
		Backorderable:     backorderable,
		LowStockThreshold: lowStock,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return Item{}, ErrItemAlreadyExists
		}
		return Item{}, fmt.Errorf("create item: %w", err)
	}
	return toItem(row), nil
}

func (r *postgresRepository) GetItemByID(ctx context.Context, id uuid.UUID) (Item, error) {
	row, err := r.queries.GetInventoryItemByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("get item: %w", err)
	}
	return toItem(row), nil
}

func (r *postgresRepository) GetItemByProductID(ctx context.Context, productID uuid.UUID) (Item, error) {
	row, err := r.queries.GetInventoryItemByProductID(ctx, productID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("get item: %w", err)
	}
	return toItem(row), nil
}

func (r *postgresRepository) GetItemByProductIDForUpdate(ctx context.Context, productID uuid.UUID) (Item, error) {
	row, err := r.queries.GetInventoryItemByProductIDForUpdate(ctx, productID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("get item for update: %w", err)
	}
	return toItem(row), nil
}

func (r *postgresRepository) ListItemsByProductIDs(ctx context.Context, productIDs []uuid.UUID) (map[uuid.UUID]Item, error) {
	if len(productIDs) == 0 {
		return map[uuid.UUID]Item{}, nil
	}
	rows, err := r.queries.ListInventoryItemsByProductIDs(ctx, productIDs)
	if err != nil {
		return nil, fmt.Errorf("list items by product ids: %w", err)
	}
	out := make(map[uuid.UUID]Item, len(rows))
	for _, row := range rows {
		out[row.ProductID] = toItem(row)
	}
	return out, nil
}

func (r *postgresRepository) UpdateItem(ctx context.Context, id uuid.UUID, tracked, backorderable bool, lowStock float64) (Item, error) {
	row, err := r.queries.UpdateInventoryItem(ctx, db.UpdateInventoryItemParams{
		ID:                id,
		Tracked:           tracked,
		Backorderable:     backorderable,
		LowStockThreshold: lowStock,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Item{}, ErrItemNotFound
		}
		return Item{}, fmt.Errorf("update item: %w", err)
	}
	return toItem(row), nil
}

func (r *postgresRepository) DeleteItem(ctx context.Context, id uuid.UUID) error {
	if err := r.queries.DeleteInventoryItem(ctx, id); err != nil {
		return fmt.Errorf("delete item: %w", err)
	}
	return nil
}

// AdjustItemQuantity applies a signed delta to inventory_items.quantity in one UPDATE (flat mode: negative on Reserve,
// positive on release) - Audit fields are left untouched - those are for operator/ERP sync writes
func (r *postgresRepository) AdjustItemQuantity(ctx context.Context, itemID uuid.UUID, delta float64) (Item, error) {
	row, err := r.queries.AdjustInventoryItemQuantity(ctx, db.AdjustInventoryItemQuantityParams{
		ID:       itemID,
		Quantity: delta,
	})
	if err != nil {
		return Item{}, fmt.Errorf("adjust item quantity: %w", err)
	}
	return toItem(row), nil
}

// SetItemQuantity is the flat-mode upsert: overwrites quantity + audit fields - Creates the row with default flags if
// it doesn't exist so an ERP push for a brand-new product Just Works
func (r *postgresRepository) SetItemQuantity(ctx context.Context, input SetItemQuantityInput) (Item, error) {
	row, err := r.queries.SetInventoryItemQuantity(ctx, db.SetInventoryItemQuantityParams{
		ProductID:        input.ProductID,
		Quantity:         input.Quantity,
		LastSyncedSource: sql.NullString{String: input.Source, Valid: input.Source != ""},
	})
	if err != nil {
		return Item{}, fmt.Errorf("set item quantity: %w", err)
	}
	return toItem(row), nil
}

// ==================== Levels ====================

func (r *postgresRepository) UpsertLevel(ctx context.Context, itemID, locationID uuid.UUID, quantity float64) (Level, error) {
	row, err := r.queries.UpsertInventoryLevel(ctx, db.UpsertInventoryLevelParams{
		InventoryItemID: itemID,
		LocationID:      locationID,
		Quantity:        quantity,
	})
	if err != nil {
		return Level{}, fmt.Errorf("upsert level: %w", err)
	}
	return toLevel(row), nil
}

func (r *postgresRepository) AdjustLevelQuantity(ctx context.Context, itemID, locationID uuid.UUID, delta float64) (Level, error) {
	row, err := r.queries.AdjustInventoryLevelQuantity(ctx, db.AdjustInventoryLevelQuantityParams{
		InventoryItemID: itemID,
		LocationID:      locationID,
		Quantity:        delta,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Level{}, ErrLevelNotFound
		}
		return Level{}, fmt.Errorf("adjust level: %w", err)
	}
	return toLevel(row), nil
}

func (r *postgresRepository) GetLevel(ctx context.Context, itemID, locationID uuid.UUID) (Level, error) {
	row, err := r.queries.GetInventoryLevel(ctx, db.GetInventoryLevelParams{
		InventoryItemID: itemID,
		LocationID:      locationID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Level{}, ErrLevelNotFound
		}
		return Level{}, fmt.Errorf("get level: %w", err)
	}
	return toLevel(row), nil
}

func (r *postgresRepository) GetLevelForUpdate(ctx context.Context, itemID, locationID uuid.UUID) (Level, error) {
	row, err := r.queries.GetInventoryLevelForUpdate(ctx, db.GetInventoryLevelForUpdateParams{
		InventoryItemID: itemID,
		LocationID:      locationID,
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Level{}, ErrLevelNotFound
		}
		return Level{}, fmt.Errorf("get level for update: %w", err)
	}
	return toLevel(row), nil
}

func (r *postgresRepository) ListLevelsByItem(ctx context.Context, itemID uuid.UUID) ([]Level, error) {
	rows, err := r.queries.ListInventoryLevelsByItem(ctx, itemID)
	if err != nil {
		return nil, fmt.Errorf("list levels: %w", err)
	}
	out := make([]Level, len(rows))
	for i, row := range rows {
		out[i] = toLevel(row)
	}
	return out, nil
}

func (r *postgresRepository) ListLevelsByItems(ctx context.Context, itemIDs []uuid.UUID) ([]Level, error) {
	if len(itemIDs) == 0 {
		return []Level{}, nil
	}
	rows, err := r.queries.ListInventoryLevelsByItems(ctx, itemIDs)
	if err != nil {
		return nil, fmt.Errorf("list levels by items: %w", err)
	}
	out := make([]Level, len(rows))
	for i, row := range rows {
		out[i] = toLevel(row)
	}
	return out, nil
}

// ==================== Reservations ====================

func (r *postgresRepository) InsertReservation(ctx context.Context, res Reservation) (Reservation, error) {
	row, err := r.queries.InsertInventoryReservation(ctx, db.InsertInventoryReservationParams{
		InventoryItemID:    res.InventoryItemID,
		LocationID:         res.LocationID,
		QuantityDelta:      res.QuantityDelta,
		Reason:             string(res.Reason),
		OrderID:            sqlnull.UUID(res.OrderID),
		OrderLineID:        sqlnull.UUID(res.OrderLineID),
		AdminID:            sqlnull.UUID(res.AdminID),
		Note:               res.Note,
		AdjustmentReasonID: sqlnull.UUID(res.AdjustmentReasonID),
		IntegrationID:      sqlnull.UUID(res.IntegrationID),
		TransferID:         sqlnull.UUID(res.TransferID),
	})
	if err != nil {
		return Reservation{}, fmt.Errorf("insert reservation: %w", err)
	}
	// Maintain the reserved counter in lockstep with the ledger (reserved += -delta), same tx as the insert manual_adjustment rows are quantity audit entries, not holds - bumping the counter for them corrupted it on every admin adjustment (phantom reserved on decreases, hidden negatives on increases)
	if res.Reason.IsHold() && res.QuantityDelta != 0 {
		if err := r.queries.AdjustInventoryLevelReserved(ctx, db.AdjustInventoryLevelReservedParams{
			InventoryItemID:  res.InventoryItemID,
			LocationID:       res.LocationID,
			ReservedQuantity: -res.QuantityDelta,
		}); err != nil {
			return Reservation{}, fmt.Errorf("maintain reserved counter: %w", err)
		}
	}
	return toReservation(row), nil
}

func (r *postgresRepository) RecomputeAllReserved(ctx context.Context) error {
	if err := r.queries.RecomputeAllLevelReserved(ctx); err != nil {
		return fmt.Errorf("recompute reserved: %w", err)
	}
	return nil
}

func (r *postgresRepository) BackfillItemQuantityFromLevels(ctx context.Context) (int64, error) {
	n, err := r.queries.BackfillItemQuantityFromLevels(ctx)
	if err != nil {
		return 0, fmt.Errorf("backfill item quantity from levels: %w", err)
	}
	return n, nil
}

func (r *postgresRepository) PreviewItemQuantityFromLevels(ctx context.Context) ([]ModeBackfillRow, error) {
	rows, err := r.queries.PreviewItemQuantityFromLevels(ctx)
	if err != nil {
		return nil, fmt.Errorf("preview item quantity from levels: %w", err)
	}
	out := make([]ModeBackfillRow, len(rows))
	for i, row := range rows {
		out[i] = ModeBackfillRow{SKU: row.Sku, Current: row.CurrentQuantity, New: row.NewQuantity}
	}
	return out, nil
}

func (r *postgresRepository) BackfillLevelsFromItemQuantity(ctx context.Context, locationID uuid.UUID) (int64, error) {
	n, err := r.queries.BackfillLevelsFromItemQuantity(ctx, locationID)
	if err != nil {
		return 0, fmt.Errorf("backfill levels from item quantity: %w", err)
	}
	return n, nil
}

func (r *postgresRepository) ZeroLevelsOutsideLocation(ctx context.Context, locationID uuid.UUID) (int64, error) {
	n, err := r.queries.ZeroLevelsOutsideLocation(ctx, locationID)
	if err != nil {
		return 0, fmt.Errorf("zero levels outside location: %w", err)
	}
	return n, nil
}

func (r *postgresRepository) ListReservationsForOrder(ctx context.Context, orderID uuid.UUID) ([]Reservation, error) {
	rows, err := r.queries.ListReservationsForOrder(ctx, uuid.NullUUID{UUID: orderID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list reservations for order: %w", err)
	}
	out := make([]Reservation, len(rows))
	for i, row := range rows {
		out[i] = toReservation(row)
	}
	return out, nil
}

// ==================== Dashboard helpers ====================

func (r *postgresRepository) ListLowStockLevels(ctx context.Context, limit int32) ([]LowStockLevel, error) {
	rows, err := r.queries.ListLowStockLevels(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list low stock levels: %w", err)
	}
	out := make([]LowStockLevel, len(rows))
	for i, row := range rows {
		lsl := LowStockLevel{
			InventoryItemID:   row.InventoryItemID,
			ProductID:         row.ProductID,
			ProductSlug:       row.ProductSlug,
			ProductSKU:        row.ProductSku,
			QuantityDecimals:  row.QuantityDecimals,
			QuantityStep:      row.QuantityStep,
			Quantity:          row.Quantity,
			LowStockThreshold: row.LowStockThreshold,
			Backorderable:     row.Backorderable,
			UpdatedAt:         row.LevelUpdatedAt,
		}
		if row.LocationID.Valid {
			id := row.LocationID.UUID
			lsl.LocationID = &id
		}
		if row.LocationSlug.Valid {
			s := row.LocationSlug.String
			lsl.LocationSlug = &s
		}
		if row.LocationName.Valid {
			s := row.LocationName.String
			lsl.LocationName = &s
		}
		out[i] = lsl
	}
	return out, nil
}

func (r *postgresRepository) ListChannelLowStockLevels(ctx context.Context, channelID uuid.UUID, limit int32) ([]LowStockLevel, error) {
	rows, err := r.queries.ListChannelLowStockLevels(ctx, db.ListChannelLowStockLevelsParams{ChannelID: channelID, Lim: limit})
	if err != nil {
		return nil, fmt.Errorf("list channel low stock levels: %w", err)
	}
	out := make([]LowStockLevel, len(rows))
	for i, row := range rows {
		out[i] = LowStockLevel{
			InventoryItemID:   row.InventoryItemID,
			ProductID:         row.ProductID,
			ProductSlug:       row.ProductSlug,
			ProductSKU:        row.ProductSku,
			QuantityDecimals:  row.QuantityDecimals,
			QuantityStep:      row.QuantityStep,
			LocationID:        &row.LocationID,
			LocationSlug:      &row.LocationSlug,
			LocationName:      &row.LocationName,
			Quantity:          row.Quantity,
			LowStockThreshold: row.LowStockThreshold,
			Backorderable:     row.Backorderable,
			UpdatedAt:         row.LevelUpdatedAt,
		}
	}
	return out, nil
}

// ListLowStockItemsFlat is the flat-mode counterpart - rows have LocationID nil
// (dashboard renders "(global)"), reusing LowStockLevel to avoid a second type
func (r *postgresRepository) ListLowStockItemsFlat(ctx context.Context, limit int32) ([]LowStockLevel, error) {
	rows, err := r.queries.ListLowStockItemsFlat(ctx, limit)
	if err != nil {
		return nil, fmt.Errorf("list low stock items flat: %w", err)
	}
	out := make([]LowStockLevel, len(rows))
	for i, row := range rows {
		out[i] = LowStockLevel{
			InventoryItemID:   row.InventoryItemID,
			ProductID:         row.ProductID,
			ProductSlug:       row.ProductSlug,
			ProductSKU:        row.ProductSku,
			QuantityDecimals:  row.QuantityDecimals,
			QuantityStep:      row.QuantityStep,
			Quantity:          row.Quantity,
			LowStockThreshold: row.LowStockThreshold,
			Backorderable:     row.Backorderable,
			UpdatedAt:         row.LevelUpdatedAt,
		}
	}
	return out, nil
}

// ==================== mappers ====================

func toLocation(row db.InventoryLocation) Location {
	return Location{
		StorefrontVisible:  row.StorefrontVisible,
		PickupEnabled:      row.PickupEnabled,
		PickupInstructions: row.PickupInstructions,
		ID:                 row.ID,
		Slug:               row.Slug,
		Name:               row.Name,
		IsActive:           row.IsActive,
		Type:               row.Type,
		Line1:              row.Line1,
		Line2:              row.Line2,
		City:               row.City,
		Region:             row.Region,
		PostalCode:         row.PostalCode,
		CountryCode:        row.CountryCode.String,
		Latitude:           nullStringToFloat(row.Latitude),
		Longitude:          nullStringToFloat(row.Longitude),
		Timezone:           row.Timezone,
		Hours:              row.Hours,
		Email:              row.Email,
		Phone:              row.Phone,
		ContactName:        row.ContactName,
		ExternalReference:  row.ExternalReference,
		Metadata:           metadataFromJSON(row.Metadata),
		CreatedAt:          row.CreatedAt,
		UpdatedAt:          row.UpdatedAt,
	}
}

func toItem(row db.InventoryItem) Item {
	item := Item{
		ID:                row.ID,
		ProductID:         row.ProductID,
		Tracked:           row.Tracked,
		Backorderable:     row.Backorderable,
		LowStockThreshold: row.LowStockThreshold,
		Quantity:          row.Quantity,
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
	}
	if row.LastSyncedAt.Valid {
		t := row.LastSyncedAt.Time
		item.LastSyncedAt = &t
	}
	if row.LastSyncedSource.Valid {
		s := row.LastSyncedSource.String
		item.LastSyncedSource = &s
	}
	return item
}

func toLevel(row db.InventoryLevel) Level {
	return Level{
		ID:               row.ID,
		InventoryItemID:  row.InventoryItemID,
		LocationID:       row.LocationID,
		Quantity:         row.Quantity,
		ReservedQuantity: row.ReservedQuantity,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}
}

func toReservation(row db.InventoryReservation) Reservation {
	r := Reservation{
		ID:              row.ID,
		InventoryItemID: row.InventoryItemID,
		LocationID:      row.LocationID,
		QuantityDelta:   row.QuantityDelta,
		Reason:          Reason(row.Reason),
		Note:            row.Note,
		CreatedAt:       row.CreatedAt,
	}
	if row.OrderID.Valid {
		id := row.OrderID.UUID
		r.OrderID = &id
	}
	if row.OrderLineID.Valid {
		id := row.OrderLineID.UUID
		r.OrderLineID = &id
	}
	if row.AdminID.Valid {
		id := row.AdminID.UUID
		r.AdminID = &id
	}
	r.IntegrationID = sqlnull.UUIDPtr(row.IntegrationID)
	r.AdjustmentReasonID = sqlnull.UUIDPtr(row.AdjustmentReasonID)
	r.TransferID = sqlnull.UUIDPtr(row.TransferID)
	return r
}

// floatToNullString round-trips an optional float to the sql.NullString sqlc
// emits for NUMERIC - avoids pgtype.Numeric, lossless for DECIMAL(9,6)
func floatToNullString(p *float64) sql.NullString {
	if p == nil {
		return sql.NullString{}
	}
	return sql.NullString{
		String: strconv.FormatFloat(*p, 'f', -1, 64),
		Valid:  true,
	}
}

func nullStringToFloat(n sql.NullString) *float64 {
	if !n.Valid || n.String == "" {
		return nil
	}
	v, err := strconv.ParseFloat(n.String, 64)
	if err != nil {
		return nil
	}
	return &v
}

func metadataToJSON(m Metadata) json.RawMessage {
	if len(m) == 0 {
		return json.RawMessage(`{}`)
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return raw
}

func metadataFromJSON(raw json.RawMessage) Metadata {
	if len(raw) == 0 {
		return Metadata{}
	}
	var m Metadata
	if err := json.Unmarshal(raw, &m); err != nil || m == nil {
		return Metadata{}
	}
	return m
}

// ==================== Adjustment reasons ====================

func (r *postgresRepository) ListAdjustmentReasons(ctx context.Context, includeInactive bool) ([]AdjustmentReason, error) {
	rows, err := r.queries.ListInventoryAdjustmentReasons(ctx, includeInactive)
	if err != nil {
		return nil, fmt.Errorf("list adjustment reasons: %w", err)
	}
	out := make([]AdjustmentReason, len(rows))
	for i, row := range rows {
		out[i] = toAdjustmentReason(row)
	}
	return out, nil
}

func (r *postgresRepository) GetAdjustmentReasonByID(ctx context.Context, id uuid.UUID) (AdjustmentReason, error) {
	row, err := r.queries.GetInventoryAdjustmentReasonByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AdjustmentReason{}, ErrReasonNotFound
		}
		return AdjustmentReason{}, fmt.Errorf("get adjustment reason: %w", err)
	}
	return toAdjustmentReason(row), nil
}

func (r *postgresRepository) GetAdjustmentReasonByCode(ctx context.Context, code string) (AdjustmentReason, error) {
	row, err := r.queries.GetInventoryAdjustmentReasonByCode(ctx, code)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AdjustmentReason{}, ErrReasonNotFound
		}
		return AdjustmentReason{}, fmt.Errorf("get adjustment reason by code: %w", err)
	}
	return toAdjustmentReason(row), nil
}

func (r *postgresRepository) CreateAdjustmentReason(ctx context.Context, input CreateAdjustmentReasonInput) (AdjustmentReason, error) {
	row, err := r.queries.CreateInventoryAdjustmentReason(ctx, db.CreateInventoryAdjustmentReasonParams{
		Code:      input.Code,
		Name:      input.Name,
		IsActive:  input.IsActive,
		SortOrder: input.SortOrder,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return AdjustmentReason{}, ErrReasonCodeTaken
		}
		return AdjustmentReason{}, fmt.Errorf("create adjustment reason: %w", err)
	}
	return toAdjustmentReason(row), nil
}

func (r *postgresRepository) UpdateAdjustmentReason(ctx context.Context, input UpdateAdjustmentReasonInput) (AdjustmentReason, error) {
	row, err := r.queries.UpdateInventoryAdjustmentReason(ctx, db.UpdateInventoryAdjustmentReasonParams{
		ID:        input.ID,
		Name:      sqlnull.String(input.Name),
		IsActive:  sqlnull.Bool(input.IsActive),
		SortOrder: sqlnull.Int32(input.SortOrder),
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return AdjustmentReason{}, ErrReasonNotFound
		}
		return AdjustmentReason{}, fmt.Errorf("update adjustment reason: %w", err)
	}
	return toAdjustmentReason(row), nil
}

// The foreign keys that point at a reason are RESTRICT, so the database is what says "in use"
func (r *postgresRepository) DeleteAdjustmentReason(ctx context.Context, id uuid.UUID) error {
	n, err := r.queries.DeleteInventoryAdjustmentReason(ctx, id)
	if err != nil {
		if pgdb.IsForeignKeyViolation(err) {
			return ErrReasonInUse
		}
		return fmt.Errorf("delete adjustment reason: %w", err)
	}
	if n == 0 {
		return ErrReasonNotFound
	}
	return nil
}

func toAdjustmentReason(row db.InventoryAdjustmentReason) AdjustmentReason {
	return AdjustmentReason{
		ID:        row.ID,
		Code:      row.Code,
		Name:      row.Name,
		IsActive:  row.IsActive,
		SortOrder: row.SortOrder,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	}
}

func isUniqueViolation(err error) bool { return pgdb.IsUniqueViolation(err) } // shared SQLSTATE-based check - the per-package copies drifted into fragile message matching

// The inventory_locations_*_retail_check constraints are the one statement of "customer access needs a retail store"
func isRetailAccessViolation(err error) bool {
	switch pgdb.ConstraintName(err) {
	case "inventory_locations_public_retail_check", "inventory_locations_pickup_retail_check":
		return true
	}
	return false
}

func (r *postgresRepository) EnsureLevel(ctx context.Context, itemID, locationID uuid.UUID) error {
	if err := r.queries.EnsureInventoryLevel(ctx, db.EnsureInventoryLevelParams{InventoryItemID: itemID, LocationID: locationID}); err != nil {
		return fmt.Errorf("ensure level: %w", err)
	}
	return nil
}

func (r *postgresRepository) LockOrder(ctx context.Context, orderID uuid.UUID) error {
	if err := r.queries.LockOrderLedger(ctx, orderID); err != nil {
		return fmt.Errorf("lock order ledger: %w", err)
	}
	return nil
}

// Orders placed together used to lock stock rows in cart-line and channel-priority order, and a cancel or a shipment in map order, so two of them could each hold a row the other wanted and Postgres killed one after a second. One lock per item, always in the same order and always before the rows, leaves no such pair - whatever order the rows are then touched in
func (r *postgresRepository) LockItems(ctx context.Context, itemIDs []uuid.UUID) error {
	ids := slices.Clone(itemIDs)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	for _, id := range slices.Compact(ids) {
		if err := r.queries.LockInventoryItem(ctx, id); err != nil {
			return fmt.Errorf("lock inventory item: %w", err)
		}
	}
	return nil
}

func (r *postgresRepository) MarkFlatRestored(ctx context.Context, orderID uuid.UUID, reason Reason) (bool, error) {
	n, err := r.queries.MarkFlatRestored(ctx, db.MarkFlatRestoredParams{OrderID: orderID, Reason: string(reason)})
	if err != nil {
		return false, fmt.Errorf("mark flat restore: %w", err)
	}
	return n == 1, nil
}

func (r *postgresRepository) PruneSettledReservations(ctx context.Context, cutoff time.Time) (int64, error) {
	n, err := r.queries.PruneSettledReservations(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("prune settled reservations: %w", err)
	}
	return n, nil
}

func (r *postgresRepository) CountLocationCommitments(ctx context.Context, locationID uuid.UUID) (int64, error) {
	n, err := r.queries.CountLocationCommitments(ctx, locationID)
	if err != nil {
		return 0, fmt.Errorf("count location commitments: %w", err)
	}
	return n, nil
}

func (r *postgresRepository) ListPublicLocations(ctx context.Context, channelID uuid.UUID) ([]Location, error) {
	rows, err := r.queries.ListPublicInventoryLocations(ctx, channelID)
	if err != nil {
		return nil, fmt.Errorf("list public locations: %w", err)
	}
	out := make([]Location, len(rows))
	for i, row := range rows {
		out[i] = toLocation(row)
	}
	return out, nil
}

func locationFilterBool(v *bool) sql.NullBool {
	if v == nil {
		return sql.NullBool{}
	}
	return sql.NullBool{Bool: *v, Valid: true}
}

func (r *postgresRepository) ListLocationsPage(ctx context.Context, search string, filter LocationFilter, limit, offset int32) ([]Location, error) {
	rows, err := r.queries.ListFilteredInventoryLocations(ctx, db.ListFilteredInventoryLocationsParams{Search: search, Types: filter.Types, City: filter.City, Active: locationFilterBool(filter.IsActive), Visible: locationFilterBool(filter.StorefrontVisible), Pickup: locationFilterBool(filter.PickupEnabled), Lim: limit, Off: offset})
	if err != nil {
		return nil, fmt.Errorf("list locations page: %w", err)
	}
	out := make([]Location, len(rows))
	for i, row := range rows {
		out[i] = toLocation(row)
	}
	return out, nil
}

func (r *postgresRepository) CountLocations(ctx context.Context, search string, filter LocationFilter) (int64, error) {
	n, err := r.queries.CountFilteredInventoryLocations(ctx, db.CountFilteredInventoryLocationsParams{Search: search, Types: filter.Types, City: filter.City, Active: locationFilterBool(filter.IsActive), Visible: locationFilterBool(filter.StorefrontVisible), Pickup: locationFilterBool(filter.PickupEnabled)})
	if err != nil {
		return 0, fmt.Errorf("count locations: %w", err)
	}
	return n, nil
}

func optionalLocationText(value *string) sql.NullString {
	if value == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: *value, Valid: true}
}

// ==================== Transfers ====================

func (r *postgresRepository) CreateTransfer(ctx context.Context, sourceLocationID, destinationLocationID uuid.UUID, note string) (Transfer, error) {
	row, err := r.queries.CreateInventoryTransfer(ctx, db.CreateInventoryTransferParams{SourceLocationID: sourceLocationID, DestinationLocationID: destinationLocationID, Note: note})
	if err != nil {
		return Transfer{}, fmt.Errorf("create transfer: %w", err)
	}
	return toTransfer(row), nil
}

func (r *postgresRepository) GetTransfer(ctx context.Context, id uuid.UUID) (Transfer, error) {
	row, err := r.queries.GetInventoryTransfer(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Transfer{}, ErrTransferNotFound
		}
		return Transfer{}, fmt.Errorf("get transfer: %w", err)
	}
	return toTransfer(row), nil
}

func (r *postgresRepository) GetTransferForUpdate(ctx context.Context, id uuid.UUID) (Transfer, error) {
	row, err := r.queries.GetInventoryTransferForUpdate(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Transfer{}, ErrTransferNotFound
		}
		return Transfer{}, fmt.Errorf("lock transfer: %w", err)
	}
	return toTransfer(row), nil
}

func (r *postgresRepository) UpdateTransferHeader(ctx context.Context, id, sourceLocationID, destinationLocationID uuid.UUID, note string) (Transfer, error) {
	row, err := r.queries.UpdateInventoryTransferHeader(ctx, db.UpdateInventoryTransferHeaderParams{ID: id, SourceLocationID: sourceLocationID, DestinationLocationID: destinationLocationID, Note: note})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Transfer{}, ErrTransferNotFound
		}
		return Transfer{}, fmt.Errorf("update transfer: %w", err)
	}
	return toTransfer(row), nil
}

func (r *postgresRepository) SetTransferStatus(ctx context.Context, id uuid.UUID, status TransferStatus) (Transfer, error) {
	row, err := r.queries.SetInventoryTransferStatus(ctx, db.SetInventoryTransferStatusParams{ID: id, Status: string(status)})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Transfer{}, ErrTransferNotFound
		}
		return Transfer{}, fmt.Errorf("set transfer status: %w", err)
	}
	return toTransfer(row), nil
}

func (r *postgresRepository) ReplaceTransferLines(ctx context.Context, transferID uuid.UUID, lines []TransferLine) error {
	if err := r.queries.DeleteInventoryTransferLines(ctx, transferID); err != nil {
		return fmt.Errorf("clear transfer lines: %w", err)
	}
	for _, line := range lines {
		_, err := r.queries.InsertInventoryTransferLine(ctx, db.InsertInventoryTransferLineParams{
			TransferID: transferID,
			ProductID:  sqlnull.UUID(line.ProductID),
			Sku:        line.SKU,
			Quantity:   line.Quantity,
			Position:   line.Position,
		})
		if err != nil {
			// The product was deleted between the SKU read and this insert
			if pgdb.IsForeignKeyViolation(err) {
				return fmt.Errorf("%w: %s", ErrTransferProductNotFound, line.SKU)
			}
			return fmt.Errorf("insert transfer line: %w", err)
		}
	}
	return nil
}

func (r *postgresRepository) ListTransferLines(ctx context.Context, transferID uuid.UUID) ([]TransferLine, error) {
	rows, err := r.queries.ListInventoryTransferLines(ctx, transferID)
	if err != nil {
		return nil, fmt.Errorf("list transfer lines: %w", err)
	}
	out := make([]TransferLine, len(rows))
	for i, row := range rows {
		out[i] = toTransferLine(row)
	}
	return out, nil
}

func (r *postgresRepository) SetTransferLineReceipt(ctx context.Context, lineID uuid.UUID, received float64, shortfallReasonID *uuid.UUID, shortfallNote string) error {
	err := r.queries.SetInventoryTransferLineReceipt(ctx, db.SetInventoryTransferLineReceiptParams{
		ID:                lineID,
		ReceivedQuantity:  received,
		ShortfallReasonID: sqlnull.UUID(shortfallReasonID),
		ShortfallNote:     shortfallNote,
	})
	if err != nil {
		return fmt.Errorf("set transfer line receipt: %w", err)
	}
	return nil
}

func (r *postgresRepository) InsertTransferEvent(ctx context.Context, transferID uuid.UUID, action TransferAction, actor Actor) error {
	err := r.queries.InsertInventoryTransferEvent(ctx, db.InsertInventoryTransferEventParams{
		TransferID:    transferID,
		Action:        string(action),
		AdminID:       sqlnull.UUID(actor.AdminID),
		IntegrationID: sqlnull.UUID(actor.IntegrationID),
	})
	if err != nil {
		return fmt.Errorf("insert transfer event: %w", err)
	}
	return nil
}

func (r *postgresRepository) ListTransferEvents(ctx context.Context, transferID uuid.UUID) ([]TransferEvent, error) {
	rows, err := r.queries.ListInventoryTransferEvents(ctx, transferID)
	if err != nil {
		return nil, fmt.Errorf("list transfer events: %w", err)
	}
	out := make([]TransferEvent, len(rows))
	for i, row := range rows {
		out[i] = TransferEvent{
			Action:        TransferAction(row.Action),
			At:            row.CreatedAt,
			AdminID:       sqlnull.UUIDPtr(row.AdminID),
			IntegrationID: sqlnull.UUIDPtr(row.IntegrationID),
			ActorName:     actorName(row.AdminFirstName, row.AdminLastName, row.AdminEmail, row.IntegrationName),
		}
	}
	return out, nil
}

func (r *postgresRepository) ListTransferNumbersInTransit(ctx context.Context) ([]string, error) {
	numbers, err := r.queries.ListInventoryTransferNumbersInTransit(ctx)
	if err != nil {
		return nil, fmt.Errorf("list transfers in transit: %w", err)
	}
	return numbers, nil
}

func (r *postgresRepository) ListTransfers(ctx context.Context, search string, filter TransferFilter, limit, offset int32) ([]Transfer, error) {
	rows, err := r.queries.ListFilteredInventoryTransfers(ctx, db.ListFilteredInventoryTransfersParams{
		Search:                 search,
		Statuses:               transferStatuses(filter.Statuses),
		SourceLocationIds:      idsOrNone(filter.SourceLocationIDs),
		DestinationLocationIds: idsOrNone(filter.DestinationLocationIDs),
		Lim:                    limit,
		Off:                    offset,
	})
	if err != nil {
		return nil, fmt.Errorf("list transfers: %w", err)
	}
	out := make([]Transfer, len(rows))
	for i, row := range rows {
		out[i] = toTransfer(row.InventoryTransfer)
		out[i].LineCount = int(row.LineCount)
	}
	return out, nil
}

func (r *postgresRepository) CountTransfers(ctx context.Context, search string, filter TransferFilter) (int64, error) {
	n, err := r.queries.CountFilteredInventoryTransfers(ctx, db.CountFilteredInventoryTransfersParams{
		Search:                 search,
		Statuses:               transferStatuses(filter.Statuses),
		SourceLocationIds:      idsOrNone(filter.SourceLocationIDs),
		DestinationLocationIds: idsOrNone(filter.DestinationLocationIDs),
	})
	if err != nil {
		return 0, fmt.Errorf("count transfers: %w", err)
	}
	return n, nil
}

func (r *postgresRepository) GetTransfersByIDs(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]Transfer, error) {
	out := make(map[uuid.UUID]Transfer, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.queries.ListInventoryTransfersByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("get transfers by ids: %w", err)
	}
	for _, row := range rows {
		t := toTransfer(row.InventoryTransfer)
		t.LineCount = int(row.LineCount)
		out[t.ID] = t
	}
	return out, nil
}

func (r *postgresRepository) ListStockHistory(ctx context.Context, itemID uuid.UUID, limit, offset int32) ([]StockHistoryEntry, error) {
	rows, err := r.queries.ListStockHistory(ctx, db.ListStockHistoryParams{InventoryItemID: itemID, Lim: limit, Off: offset})
	if err != nil {
		return nil, fmt.Errorf("list stock history: %w", err)
	}
	out := make([]StockHistoryEntry, len(rows))
	for i, row := range rows {
		out[i] = StockHistoryEntry{
			ID:                 row.ID,
			CreatedAt:          row.CreatedAt,
			LocationID:         row.LocationID,
			QuantityDelta:      row.QuantityDelta,
			Reason:             Reason(row.Reason),
			AdjustmentReasonID: sqlnull.UUIDPtr(row.AdjustmentReasonID),
			TransferID:         sqlnull.UUIDPtr(row.TransferID),
			Note:               row.Note,
			AdminID:            sqlnull.UUIDPtr(row.AdminID),
			IntegrationID:      sqlnull.UUIDPtr(row.IntegrationID),
			ActorName:          actorName(row.AdminFirstName, row.AdminLastName, row.AdminEmail, row.IntegrationName),
		}
	}
	return out, nil
}

func (r *postgresRepository) CountStockHistory(ctx context.Context, itemID uuid.UUID) (int64, error) {
	n, err := r.queries.CountStockHistory(ctx, itemID)
	if err != nil {
		return 0, fmt.Errorf("count stock history: %w", err)
	}
	return n, nil
}

func (r *postgresRepository) ListIncomingForProduct(ctx context.Context, productID uuid.UUID) ([]Incoming, error) {
	rows, err := r.queries.ListIncomingForProduct(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("list incoming stock: %w", err)
	}
	out := make([]Incoming, len(rows))
	for i, row := range rows {
		out[i] = Incoming{LocationID: row.DestinationLocationID, Quantity: row.Quantity}
	}
	return out, nil
}

// Never nil: the query tells "no filter" by an empty array, and a nil slice reaches Postgres as NULL
func transferStatuses(statuses []TransferStatus) []string {
	out := make([]string, len(statuses))
	for i, status := range statuses {
		out[i] = string(status)
	}
	return out
}

// The same for a list of ids
func idsOrNone(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

// An admin by name, or by email when the name is empty; else the integration - nil when the row that would say is gone
func actorName(adminFirst, adminLast, adminEmail, integration sql.NullString) *string {
	if adminEmail.Valid {
		name := strings.TrimSpace(adminFirst.String + " " + adminLast.String)
		if name == "" {
			name = adminEmail.String
		}
		return &name
	}
	return sqlnull.StringPtr(integration)
}

func toTransfer(row db.InventoryTransfer) Transfer {
	return Transfer{
		ID:                    row.ID,
		Number:                row.Number,
		SourceLocationID:      row.SourceLocationID,
		DestinationLocationID: row.DestinationLocationID,
		Status:                TransferStatus(row.Status),
		Note:                  row.Note,
		ShippedAt:             sqlnull.TimePtr(row.ShippedAt),
		ReceivedAt:            sqlnull.TimePtr(row.ReceivedAt),
		CancelledAt:           sqlnull.TimePtr(row.CancelledAt),
		CreatedAt:             row.CreatedAt,
		UpdatedAt:             row.UpdatedAt,
	}
}

func toTransferLine(row db.InventoryTransferLine) TransferLine {
	return TransferLine{
		ID:                row.ID,
		TransferID:        row.TransferID,
		ProductID:         sqlnull.UUIDPtr(row.ProductID),
		SKU:               row.Sku,
		Quantity:          row.Quantity,
		ReceivedQuantity:  nullStringToFloat(row.ReceivedQuantity),
		ShortfallReasonID: sqlnull.UUIDPtr(row.ShortfallReasonID),
		ShortfallNote:     row.ShortfallNote,
		Position:          row.Position,
	}
}
