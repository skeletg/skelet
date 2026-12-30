package media

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrKeyTemplate, "MEDIA_KEY_TEMPLATE_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrTypeMismatch, "MEDIA_TYPE_MISMATCH", apperr.ClassValidation) // the code medialibrary and catalog register their alias of it with
	apperr.RegisterSentinel(ErrNotSVG, "MEDIA_NOT_SVG", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrSVGUnsanitized, "MEDIA_SVG_UNSAFE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrSourceTooLarge, "MEDIA_SOURCE_TOO_LARGE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrUnsupportedSource, "MEDIA_SOURCE_UNSUPPORTED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrBusy, "MEDIA_BUSY", apperr.ClassUnavailable)
}
