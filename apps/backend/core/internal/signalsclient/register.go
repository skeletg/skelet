package signalsclient

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrUnavailable, "SIGNALS_UNAVAILABLE", apperr.ClassUnavailable)
	apperr.RegisterSentinel(ErrAdminInactive, "SIGNALS_ADMIN_INACTIVE", apperr.ClassForbidden)
}
