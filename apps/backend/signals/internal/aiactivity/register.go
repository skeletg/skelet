package aiactivity

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(ErrInvalid, "AI_ACTIVITY_INVALID", apperr.ClassValidation)
}
