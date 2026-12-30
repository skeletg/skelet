package medialibrary

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/skeletg/skelet/apps/backend/core/internal/media"
	"github.com/skeletg/skelet/apps/backend/core/lib/objstore"
)

// RequestStagedUpload signs an upload for someone who is not the shop's staff. It is signed into the private store and
// recorded as private, so the file has no address and nothing serves it until AcceptStaged has read it. An install with
// no private store - development only - stages it in the media store, where it is checked in place
func (s *Service) RequestStagedUpload(ctx context.Context, in StagedUploadInput) (RequestUploadResult, error) {
	if len(in.Types) > 0 && !slices.Contains(in.Types, in.MimeType) {
		return RequestUploadResult{}, fmt.Errorf("%w: %s", ErrInvalidMimeType, in.MimeType)
	}
	into := Public
	if s.HasPrivate() {
		into = Private
	}
	return s.RequestUpload(ctx, RequestUploadInput{Path: in.Dir, Visibility: into, Filename: in.Filename, MimeType: in.MimeType, SizeBytes: in.SizeBytes})
}

// The object a row names is not in its store. Either it never arrived, or another accept of the same file has just
// published it and taken it from where it was staged - the row says which
var errNotInStore = errors.New("the staged object is not in its store") //apperr:unclassified publish's own signal - Accept looks once more and then answers ErrUploadNotReceived, so this never leaves the package

// AcceptStaged publishes a staged upload: it was staged in this folder, it has arrived, and its bytes are the type it was
// declared as. Only then is it copied to the media store, given an address and marked ready, with a picture's size as the
// file has it. A file accepted before is answered as it is
func (s *Service) AcceptStaged(ctx context.Context, in AcceptInput) (Accepted, error) {
	dir, err := s.libraryPath(in.Dir)
	if err != nil || dir == "" {
		return Accepted{}, ErrNotStagedHere
	}
	// Twice at most: the second look is for a file a concurrent accept published while this one was looking for it
	for attempt := range 2 {
		asset, err := s.repo.GetAssetByID(ctx, in.AssetID)
		if errors.Is(err, ErrAssetNotFound) {
			return Accepted{}, ErrNotStagedHere
		}
		if err != nil {
			return Accepted{}, err
		}
		// A file an admin put in the library is not a shopper's upload, whichever folder it sits in
		if asset.DirectoryPrefix != dir || asset.CreatedBy != nil {
			return Accepted{}, ErrNotStagedHere
		}
		if asset.Status == AssetStatusReady {
			// Finished and private is a file taken back out of public reach, not one waiting to be published
			if asset.Visibility == Private {
				return Accepted{}, ErrNotStagedHere
			}
			asset.URL = s.addressOf(asset)
			return Accepted{Asset: asset, WasPublished: true}, nil
		}
		asset, err = s.publish(ctx, asset)
		if errors.Is(err, errNotInStore) {
			if attempt == 0 {
				continue
			}
			return Accepted{}, ErrUploadNotReceived
		}
		if err != nil {
			return Accepted{}, err
		}
		asset.URL = s.addressOf(asset)
		return Accepted{Asset: asset}, nil
	}
	return Accepted{}, ErrUploadNotReceived
}

// Checks a pending upload and makes it a ready, public file
func (s *Service) publish(ctx context.Context, asset Asset) (Asset, error) {
	st, err := s.store(asset.Visibility)
	if err != nil {
		return Asset{}, err
	}
	_, _, exists, err := st.Head(ctx, asset.ObjectKey)
	if err != nil {
		return Asset{}, fmt.Errorf("head uploaded object: %w", err)
	}
	if !exists {
		return Asset{}, errNotInStore
	}

	var seen media.Inspection
	if asset.Visibility == Private {
		seen, err = s.checkAndCopyOut(ctx, st, asset)
	} else {
		// Already where it will be served from: an install with no private store, or an upload from before there was staging
		seen, err = media.Inspect(ctx, st, asset.ObjectKey, asset.MimeType)
		if errors.Is(err, ErrTypeMismatch) {
			s.discardUpload(ctx, st, asset)
		}
	}
	if err != nil {
		return Asset{}, err
	}
	var width, height *int32
	if seen.Sized {
		width, height = &seen.Width, &seen.Height
	}
	return s.repo.ConfirmAssetUpload(ctx, asset.ID, width, height, adminIDFromContext(ctx))
}

// Reads a privately staged file once: checks it as it is read and writes those same bytes into the media store, under the
// same key. The row is repointed only once the copy is there, and the staged object dropped only after that
// Its signed upload URL goes on working for a while. It was signed for the private store, so whatever is sent to it from
// here on lands where nothing reads it, and is swept
func (s *Service) checkAndCopyOut(ctx context.Context, from Storage, asset Asset) (media.Inspection, error) {
	body, err := from.GetStream(ctx, asset.ObjectKey)
	if errors.Is(err, objstore.ErrObjectNotFound) {
		return media.Inspection{}, errNotInStore
	}
	if err != nil {
		return media.Inspection{}, fmt.Errorf("read uploaded object: %w", err)
	}
	defer func() { _ = body.Close() }()

	seen, whole, err := media.InspectStream(body, asset.MimeType)
	if errors.Is(err, ErrTypeMismatch) {
		s.discardUpload(ctx, from, asset)
		return media.Inspection{}, ErrTypeMismatch
	}
	if err != nil {
		return media.Inspection{}, err
	}
	if err := s.storage.UploadStream(ctx, asset.ObjectKey, asset.MimeType, whole); err != nil {
		return media.Inspection{}, fmt.Errorf("publish accepted upload: %w", err)
	}
	if _, err := s.repo.UpdateAssetLocation(ctx, asset.ID, asset.DirectoryPrefix, asset.Filename, asset.ObjectKey, Public, adminIDFromContext(ctx)); err != nil {
		dropCopy(ctx, s.storage, asset.ObjectKey)
		return media.Inspection{}, err
	}
	if err := from.Delete(context.WithoutCancel(ctx), asset.ObjectKey); err != nil {
		slog.WarnContext(ctx, "media library: a published upload's staged copy was left behind", "key", asset.ObjectKey, "err", err)
	}
	return seen, nil
}
