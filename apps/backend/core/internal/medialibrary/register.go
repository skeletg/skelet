package medialibrary

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrAssetNotFound, "MEDIA_ASSET_NOT_FOUND", apperr.ClassNotFound)

	apperr.RegisterSentinel(ErrPathTaken, "MEDIA_PATH_TAKEN", apperr.ClassConflict)

	apperr.RegisterSentinel(ErrAssetNotPending, "MEDIA_ASSET_NOT_PENDING", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrDirectoryNotEmpty, "MEDIA_DIRECTORY_NOT_EMPTY", apperr.ClassConflict)

	apperr.RegisterSentinel(ErrInvalidMimeType, "MEDIA_INVALID_MIME_TYPE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrFileTooLarge, "MEDIA_FILE_TOO_LARGE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrUploadNotReceived, "MEDIA_UPLOAD_NOT_RECEIVED", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrTypeMismatch, "MEDIA_TYPE_MISMATCH", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrNotStagedHere, "MEDIA_UPLOAD_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidPath, "MEDIA_INVALID_PATH", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidFilename, "MEDIA_INVALID_FILENAME", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrRootRenameNotAllow, "MEDIA_ROOT_RENAME_NOT_ALLOWED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrRootDeleteNotAllowed, "MEDIA_ROOT_DELETE_NOT_ALLOWED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrReservedPath, "MEDIA_RESERVED_PATH", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidSize, "MEDIA_INVALID_SIZE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidDimensions, "MEDIA_INVALID_DIMENSIONS", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidFocalPoint, "MEDIA_INVALID_FOCAL_POINT", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrNotEditable, "MEDIA_NOT_EDITABLE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrNoPrivateStore, "MEDIA_NO_PRIVATE_STORE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrPrivateAsset, "MEDIA_PRIVATE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrStillPublic, "MEDIA_STILL_PUBLIC", apperr.ClassUnavailable)
	apperr.RegisterSentinel(ErrSharePublic, "MEDIA_SHARE_PUBLIC", apperr.ClassValidation)
}
