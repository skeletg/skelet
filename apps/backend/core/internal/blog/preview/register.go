package preview

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrInvalid, "PREVIEW_NOT_FOUND", apperr.ClassNotFound) // unknown, expired and malformed alike: the storefront answers no preview, and never says which
	apperr.RegisterSentinel(ErrUnavailable, "PREVIEW_UNAVAILABLE", apperr.ClassUnavailable)
}
