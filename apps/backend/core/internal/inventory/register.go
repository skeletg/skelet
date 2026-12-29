package inventory

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrInvalidLocationType, "INVENTORY_INVALID_LOCATION_TYPE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrRetailLocationRequired, "INVENTORY_RETAIL_LOCATION_REQUIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrLocationNotFound, "INVENTORY_LOCATION_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrItemNotFound, "INVENTORY_ITEM_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrLevelNotFound, "INVENTORY_LEVEL_NOT_FOUND", apperr.ClassNotFound)

	apperr.RegisterSentinel(ErrLocationSlugTaken, "INVENTORY_LOCATION_SLUG_TAKEN", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrItemAlreadyExists, "INVENTORY_ITEM_EXISTS", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrInsufficientStock, "INSUFFICIENT_STOCK", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrNoLocationsForChannel, "NO_LOCATIONS_FOR_CHANNEL", apperr.ClassConflict)

	apperr.RegisterSentinel(ErrInvalidSlug, "INVENTORY_INVALID_SLUG", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrNegativeQuantity, "INVENTORY_NEGATIVE_QUANTITY", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrFlatModePerLocation, "INVENTORY_FLAT_MODE_PER_LOCATION", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrLocationNameRequired, "INVENTORY_LOCATION_NAME_REQUIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidCoordinates, "INVENTORY_INVALID_COORDINATES", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrLocationInactive, "INVENTORY_LOCATION_INACTIVE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrLocationInUse, "INVENTORY_LOCATION_IN_USE", apperr.ClassConflict)

	apperr.RegisterSentinel(ErrReasonNotFound, "INVENTORY_REASON_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrReasonInvalidCode, "INVENTORY_REASON_INVALID_CODE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrReasonNameRequired, "INVENTORY_REASON_NAME_REQUIRED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrReasonCodeTaken, "INVENTORY_REASON_CODE_TAKEN", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrReasonInUse, "INVENTORY_REASON_IN_USE", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrReasonUnknown, "INVENTORY_REASON_UNKNOWN", apperr.ClassValidation)

	apperr.RegisterSentinel(ErrTransferNotFound, "INVENTORY_TRANSFER_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrTransferSameLocation, "INVENTORY_TRANSFER_SAME_LOCATION", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTransferLineQuantity, "INVENTORY_TRANSFER_LINE_QUANTITY", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTransferDuplicateProduct, "INVENTORY_TRANSFER_DUPLICATE_PRODUCT", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTransferProductNotFound, "INVENTORY_TRANSFER_PRODUCT_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrTransferWrongStatus, "INVENTORY_TRANSFER_WRONG_STATUS", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrTransferEmpty, "INVENTORY_TRANSFER_EMPTY", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTransferInsufficientStock, "INVENTORY_TRANSFER_INSUFFICIENT_STOCK", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrTransferReceivedQuantity, "INVENTORY_TRANSFER_RECEIVED_QUANTITY", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTransfersInTransit, "INVENTORY_TRANSFERS_IN_TRANSIT", apperr.ClassConflict)

	// A stock import's row error, in the words the importer shows - registered so it never reaches a caller as an internal one
	apperr.RegisterSentinel(ErrStockOutOfScope, "INVENTORY_STOCK_OUT_OF_SCOPE", apperr.ClassForbidden)
}
