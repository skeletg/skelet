package analytics

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(errNoAggregateKey, "AGGREGATE_KEY_MISSING", apperr.ClassUnavailable)
	apperr.RegisterSentinel(ErrErasureInFlight, "ERASURE_IN_FLIGHT", apperr.ClassConflict)
}
