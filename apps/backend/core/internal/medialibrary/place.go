package medialibrary

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/media"
)

// Place puts a file in the store its use now calls for, keeping its folder and name: out of public reach when what it was
// attached to has been taken down, back when that is undone. Going private takes the original and its resized copies out
// of the media store, and fails with ErrStillPublic - the row unchanged - if it could not, so the caller knows to try again
// Nothing to do, and no error, when the file is already there, when it no longer exists, or when the install has no
// private store to move it into
func (s *Service) Place(ctx context.Context, assetID uuid.UUID, to Visibility) error {
	if !s.HasPrivate() {
		return nil
	}
	to = to.OrPublic()
	asset, err := s.repo.GetAssetByID(ctx, assetID)
	if errors.Is(err, ErrAssetNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	was := asset.Visibility.OrPublic()
	if was == to {
		return nil
	}
	from, err := s.store(was)
	if err != nil {
		return err
	}
	_, _, there, err := from.Head(ctx, asset.ObjectKey)
	if err != nil {
		return err
	}
	if !there {
		// A row whose file never arrived, or is already gone: there is nothing to carry across, and failing here would
		// have every later pass fail on the same row. What the row says is all there is to move
		if _, err := s.repo.UpdateAssetLocation(ctx, asset.ID, asset.DirectoryPrefix, asset.Filename, asset.ObjectKey, to, adminIDFromContext(ctx)); err != nil {
			return err
		}
		if was == Public && media.CanResize(asset.MimeType) {
			s.dropDerived(ctx, from, asset.ObjectKey)
		}
		return nil
	}
	_, err = s.MoveAsset(ctx, MoveAssetInput{ID: asset.ID, From: was, TargetPath: asset.DirectoryPrefix, Visibility: &to})
	return err
}
