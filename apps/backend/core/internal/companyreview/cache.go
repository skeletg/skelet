package companyreview

import (
	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/revalidate"
)

// CacheSurface is the storefront cache area a channel's rating and its list of reviews are kept under
const CacheSurface = "companyreviews"

// CacheAllTag is on every cached read of the surface, whichever channel it is for - what a purge names when it can't
// say which channel changed
const CacheAllTag = "company-reviews:all"

// CacheTag is on every cached read of one channel's rating and reviews
func CacheTag(channelID uuid.UUID) string { return "company-reviews:" + channelID.String() }

func init() {
	revalidate.RegisterSurface(revalidate.Surface{Key: CacheSurface, Label: "Company reviews", AllTag: CacheAllTag, DefaultEnabled: true})
}
