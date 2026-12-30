package linkgraph

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrNoCrawl, "SEO_CRAWL_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrNoBaseline, "SEO_CRAWL_NO_BASELINE", apperr.ClassNotFound)
}
