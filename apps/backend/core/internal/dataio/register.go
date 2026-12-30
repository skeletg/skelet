package dataio

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// The codes the admin resolvers already answer these with (dataJobError): registered here so the upload route, the job runner and anything else that meets one says the same
func init() {
	apperr.RegisterSentinel(ErrUnknownResource, "DATA_UNSUPPORTED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrUnknownFormat, "DATA_UNSUPPORTED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrNotImportable, "DATA_UNSUPPORTED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrNotExportable, "DATA_UNSUPPORTED", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidOption, "DATA_INVALID_OPTION", apperr.ClassValidation)
}
