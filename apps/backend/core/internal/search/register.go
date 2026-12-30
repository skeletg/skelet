package search

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrFallbackSaturated, "SEARCH_UNAVAILABLE", apperr.ClassUnavailable) // the code an unhealthy cluster answers with: to a caller both are search being down
}
