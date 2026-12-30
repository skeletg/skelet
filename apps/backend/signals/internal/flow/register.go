package flow

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// What each of the package's sentinels is, so the contract answers it by its class and nothing has to read its wording
func init() {
	apperr.RegisterSentinel(ErrNotFound, "FLOW_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrInvalid, "FLOW_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrMomentTaken, "FLOW_MOMENT_TAKEN", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrAlreadyInFlow, "FLOW_ALREADY_ENROLLED", apperr.ClassConflict)
	apperr.RegisterSentinel(errEmailNotFound, "FLOW_EMAIL_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(errNoOrderSnapshot, "FLOW_NO_ORDER_SNAPSHOT", apperr.ClassInternal)
}
