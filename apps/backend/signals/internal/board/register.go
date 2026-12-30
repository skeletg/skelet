package board

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(ErrNotFound, "BOARD_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrInvalid, "BOARD_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrStale, "BOARD_STALE", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrForbidden, "BOARD_FORBIDDEN", apperr.ClassForbidden)
}
