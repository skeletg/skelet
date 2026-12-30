package segment

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(ErrSegmentNotFound, "SEGMENT_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrInvalid, "SEGMENT_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrSlugTaken, "SEGMENT_SLUG_TAKEN", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrSlugImmutable, "SEGMENT_SLUG_IMMUTABLE", apperr.ClassValidation)
}
