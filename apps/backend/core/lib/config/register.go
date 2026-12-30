package config

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// A setting is read and written by name through the admin API, so each of these reaches an admin: none of them is boot-only
func init() {
	apperr.RegisterSentinel(ErrUnknownPath, "CONFIG_UNKNOWN_PATH", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrInvalidValue, "CONFIG_VALUE_INVALID", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrInvalidScope, "CONFIG_INVALID_SCOPE", apperr.ClassValidation)
	apperr.RegisterSentinel(ErrSecretCipherUnavailable, "CONFIG_CIPHER_UNAVAILABLE", apperr.ClassUnavailable)
	apperr.RegisterSentinel(ErrStoreUnavailable, "CONFIG_STORE_UNAVAILABLE", apperr.ClassUnavailable)
}
