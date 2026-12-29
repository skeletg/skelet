package medialibrary

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/internal/media"
)

// How many rows one pass of a sweep asks for. A sweep keeps asking until a pass comes back short
const sweepBatch = 500

// The folders shoppers upload into, each under one folder per product
var stagedFolders = []string{"reviews", "product-options"}

// How deep under a staged folder an object can sit: the product's folder, then whatever the key template adds
const stagedWalkDepth = 6

// CleanupProductOptionUploads deletes customer option uploads that never attached to a cart line (or whose line was removed) - presigned uploads land here with no confirm step, so without this sweep abandoned artwork accumulates forever. Assets referenced by any cart or order line are kept
// Every one that qualifies goes, maxRows at a time: a day's uploads past the first batch used to wait a day for the next
func (s *Service) CleanupProductOptionUploads(ctx context.Context, olderThan time.Duration, maxRows int32) (int, error) {
	cutoff := time.Now().Add(-olderThan)
	return s.sweepUploads(ctx, maxRows, func() ([]Asset, error) {
		return s.repo.ListOrphanProductOptionAssets(ctx, cutoff, maxRows)
	})
}

// CleanupReviewUploads deletes the review uploads no review took: a photo staged by a shopper who never sent the review,
// or published by a submission that was refused and not sent again. A file a review holds is never listed, whatever the
// review's standing, and neither is one an admin put in the folder through the library
func (s *Service) CleanupReviewUploads(ctx context.Context, olderThan time.Duration) (int, error) {
	cutoff := time.Now().Add(-olderThan)
	return s.sweepUploads(ctx, sweepBatch, func() ([]Asset, error) {
		return s.repo.ListUnattachedReviewUploads(ctx, cutoff, sweepBatch)
	})
}

// Runs a sweep's query until it comes back short. Each row it lists is deleted before the next pass, so a pass never
// lists the same rows twice - and the first one that cannot be deleted ends the sweep, since the next pass would only
// list it again
func (s *Service) sweepUploads(ctx context.Context, batch int32, next func() ([]Asset, error)) (int, error) {
	deleted := 0
	for {
		unused, err := next()
		if err != nil {
			return deleted, err
		}
		for _, a := range unused {
			if err := s.dropUnused(ctx, a); err != nil {
				return deleted, err
			}
			deleted++
		}
		if batch <= 0 || len(unused) < int(batch) {
			return deleted, nil
		}
		if err := ctx.Err(); err != nil {
			return deleted, err
		}
	}
}

// Removes an upload nobody used from wherever it can be, then its row
// object first - if the row delete then fails the next sweep still sees the row and retries, whereas a deleted row would leak the object forever
func (s *Service) dropUnused(ctx context.Context, a Asset) error {
	st, err := s.store(a.Visibility)
	if err != nil {
		return err
	}
	if err := st.Delete(ctx, a.ObjectKey); err != nil {
		return fmt.Errorf("delete unused upload %q: %w", a.ObjectKey, err)
	}
	if s.HasPrivate() {
		// The same key in the other store. A staged file being published when its process died has a copy in the media
		// store under a row that still says private; a published one can have had a second file sent to its signed URL
		other := s.storage
		if st == s.storage {
			other = s.private
		}
		if err := other.Delete(ctx, a.ObjectKey); err != nil {
			return fmt.Errorf("delete unused upload %q from the other store: %w", a.ObjectKey, err)
		}
	}
	// Only a file that had an address can have had smaller copies made of it
	if a.Visibility.OrPublic() == Public && media.CanResize(a.MimeType) {
		s.dropDerived(ctx, s.storage, a.ObjectKey)
	}
	if err := s.repo.DeleteAsset(ctx, a.ID); err != nil {
		return fmt.Errorf("delete unused upload %s: %w", a.ID, err)
	}
	return nil
}

// CleanupStagedObjects deletes what sits in the private store's upload folders under no row: a file sent to a signed
// upload URL after the upload it was signed for had been published or swept. Nothing reads such an object, and nothing
// else would ever remove it. An object a private row names - a file still staged, a rejected review's photo - is kept,
// whatever its age, and so is anything younger than olderThan
// Does nothing on an install with no private store, where an upload is signed for the key it is served from
func (s *Service) CleanupStagedObjects(ctx context.Context, olderThan time.Duration) (int, error) {
	if !s.HasPrivate() {
		return 0, nil
	}
	cutoff := time.Now().Add(-olderThan)
	deleted := 0
	for _, folder := range stagedFolders {
		n, err := s.sweepStagedUnder(ctx, s.objectPrefix(folder), cutoff, stagedWalkDepth)
		deleted += n
		if err != nil {
			return deleted, err
		}
	}
	return deleted, nil
}

func (s *Service) sweepStagedUnder(ctx context.Context, prefix string, cutoff time.Time, depth int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	dirs, objects, err := s.private.ListDirectoryContents(ctx, prefix)
	if err != nil {
		return 0, fmt.Errorf("list staged uploads under %q: %w", prefix, err)
	}
	var old []string
	for _, o := range objects {
		// A store that cannot say when an object was written gives no ground to call it abandoned
		if !o.LastModified.IsZero() && o.LastModified.Before(cutoff) {
			old = append(old, o.Key)
		}
	}
	deleted := 0
	for len(old) > 0 {
		chunk := old[:min(len(old), sweepBatch)]
		old = old[len(chunk):]
		held, err := s.repo.ListPrivateAssetKeys(ctx, chunk)
		if err != nil {
			return deleted, err
		}
		named := make(map[string]bool, len(held))
		for _, k := range held {
			named[k] = true
		}
		for _, key := range chunk {
			if named[key] {
				continue
			}
			if err := s.private.Delete(ctx, key); err != nil {
				return deleted, fmt.Errorf("delete staged object %q: %w", key, err)
			}
			deleted++
		}
	}
	if depth <= 0 {
		if len(dirs) > 0 {
			slog.WarnContext(ctx, "media library: staged uploads nested deeper than the sweep looks", "under", prefix)
		}
		return deleted, nil
	}
	for _, dir := range dirs {
		n, err := s.sweepStagedUnder(ctx, dir, cutoff, depth-1)
		deleted += n
		if err != nil {
			return deleted, err
		}
	}
	return deleted, nil
}
