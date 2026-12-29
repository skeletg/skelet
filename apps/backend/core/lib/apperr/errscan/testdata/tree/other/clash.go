package other

import (
	"errors"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// No registration in this package at all
var ErrElsewhere = errors.New("declared here, registered by a neighbour")

func clash() error {
	return apperr.New("SHOP_CLOSED", apperr.ClassValidation, "the same code under a second class")
}
