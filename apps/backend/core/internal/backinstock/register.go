package backinstock

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrNotSoldHere, "BACK_IN_STOCK_NOT_SOLD_HERE", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrTooManyRequested, "BACK_IN_STOCK_TOO_MANY_REQUESTS", apperr.ClassRateLimited)
	apperr.RegisterSentinel(ErrInvalidEmail, "BACK_IN_STOCK_INVALID_EMAIL", apperr.ClassValidation)
}
