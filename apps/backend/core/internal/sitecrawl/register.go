package sitecrawl

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrAlreadyRunning, "SEO_CRAWL_ALREADY_RUNNING", apperr.ClassConflict)
}
