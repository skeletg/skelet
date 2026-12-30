package customerio

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

var (
	errInvalidEmail    = apperr.Invalid("email is missing or malformed")
	errChannelRequired = apperr.Invalid("customers belong to a channel - pick one for this run")
)
