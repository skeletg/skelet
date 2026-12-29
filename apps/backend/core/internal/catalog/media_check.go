package catalog

import (
	"context"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/internal/media"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// How long removing a refused upload may take, on a context of its own - the request that found it may be gone by then
const refusedDeleteTimeout = 15 * time.Second

// Reads an upload that has arrived, before its row is marked ready, and answers with the size to record. What a file was
// declared as is the client's word: a page or a script declared a picture is ErrTypeMismatch here
// A picture's size is read from the file. The caller's is used only for a type that can't be measured - HEIC and HEIF -
// and is required there, as it always was for every picture
func (s *core) uploadSize(ctx context.Context, key, mime string, width, height int32) (int32, int32, error) {
	seen, err := media.Inspect(ctx, s.media, key, mime)
	if err != nil {
		return 0, 0, err
	}
	if seen.Sized {
		return seen.Width, seen.Height, nil
	}
	if width <= 0 || height <= 0 {
		return 0, 0, ErrInvalidDimensions
	}
	return width, height, nil
}

// Deletes the object of an upload that was refused, and reports whether it is gone. The row that names it is removed only
// then: it is the only record of where the file is, and a delete the store refuses leaves it for the next try to find
func (s *core) removeRefused(ctx context.Context, key string) bool {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refusedDeleteTimeout)
	defer cancel()
	if err := s.media.Delete(ctx, key); err != nil {
		applog.From(ctx).Warn("media: an upload that is not its declared type could not be deleted", "key", key, "err", err)
		return false
	}
	return true
}
