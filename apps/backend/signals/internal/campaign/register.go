package campaign

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(ErrNotFound, "CAMPAIGN_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrInvalid, "CAMPAIGN_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrWrongState, "CAMPAIGN_WRONG_STATE", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrSendFailed, "CAMPAIGN_TEST_SEND_FAILED", apperr.ClassUnavailable)
}
