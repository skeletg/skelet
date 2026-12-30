package objstore

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

func init() {
	apperr.RegisterSentinel(ErrInvalidKey, "OBJECT_KEY_INVALID", apperr.ClassValidation)
	// A caller that expects a miss asks errors.Is and answers in its own words. One that reaches a request unasked is a record pointing at a file the store does not have - a fault, and its message names the key, which is not the shopper's to read
	apperr.RegisterSentinel(ErrObjectNotFound, "OBJECT_MISSING", apperr.ClassInternal)
}
