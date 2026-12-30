package spinech

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	// A shed event is the suite refusing a write it has no room for, which a caller reads as it reads a rate limit: not taken, and not a suite it could not reach
	apperr.RegisterSentinel(errBufferFull, "SPINE_BUFFER_FULL", apperr.ClassRateLimited)
}
