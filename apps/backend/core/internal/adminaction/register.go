package adminaction

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrUnknownAction, "ADMIN_ACTION_UNKNOWN", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrInvalidArgs, "ADMIN_ACTION_INVALID_ARGS", apperr.ClassValidation)
}
