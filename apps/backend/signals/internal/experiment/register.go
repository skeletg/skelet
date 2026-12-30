package experiment

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(ErrNotFound, "EXPERIMENT_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrInvalid, "EXPERIMENT_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrKeyTaken, "EXPERIMENT_KEY_TAKEN", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrLocked, "EXPERIMENT_LOCKED", apperr.ClassConflict)
}
