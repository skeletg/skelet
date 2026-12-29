package wiring

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/media"
	"github.com/skeletg/skelet/apps/backend/core/internal/medialibrary"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// GET <this><asset id> hands a moderator a review's photo or video, or with ?w=<pixels> a smaller copy of a picture. It is
// the only way to the media of a rejected review, which has no address once it is out of the media store
// The gate is the review's, not the library's: whoever may view a review on its channel may see what it was submitted
// with, with no grant on the media library at all - and a file no review holds is not found here, whoever asks
const reviewMediaPath = "/api/admin/reviews/media/"

// What the route asks of the review service: the channels of the reviews that hold a file
type reviewMediaChannels interface {
	MediaChannels(ctx context.Context, assetID uuid.UUID) ([]uuid.UUID, error)
}

func reviewMediaHandler(lib *medialibrary.Service, reviews reviewMediaChannels, adminSvc auth.ScopedPermissionChecker, public, private *media.Transformer) http.Handler {
	return serveMediaFile(mediaFiles{
		prefix: reviewMediaPath,
		open:   lib.Open,
		asset:  lib.GetAnyAsset,
		resize: resizeInItsHalf(public, private),
		allowed: func(ctx context.Context, a medialibrary.Asset) error {
			channels, err := reviews.MediaChannels(ctx, a.ID)
			if err != nil {
				return err
			}
			if len(channels) == 0 {
				return medialibrary.ErrAssetNotFound
			}
			// Reviews written before one review held one file can share one across channels: viewing any of them is enough
			var refusal error
			for _, ch := range channels {
				refusal = auth.RequireChannelPermission(ctx, adminSvc, "reviews.view", ch, nil)
				if refusal == nil || !errors.Is(refusal, auth.ErrForbidden) {
					return refusal
				}
			}
			return refusal
		},
	})
}
