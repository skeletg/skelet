package emailtrack

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrInvalid, "EMAIL_LINK_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrNoLinkSecret, "NOT_CONFIGURED", apperr.ClassUnavailable)
}
