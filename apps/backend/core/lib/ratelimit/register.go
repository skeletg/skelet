package ratelimit

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrLimited, "RATE_LIMITED", apperr.ClassRateLimited)
}
