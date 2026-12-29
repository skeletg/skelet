package shop

import (
	"errors"
	"fmt"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

var ErrGone = errors.New("the shop is gone")

var (
	ErrOdd   = errors.New("an odd one nobody registered")
	errQuiet = errors.New("only ever compared inside this package") //apperr:unclassified never returned to a caller
	ErrBuilt = apperr.New("SHOP_BUILT", apperr.ClassConflict, "built with its class")
	ErrShort = apperr.Conflict("built by a short constructor").With("references", 2)
	ErrFmt   = fmt.Errorf("a formatted sentinel")
	notAnErr = "just a string"
)

func init() {
	apperr.RegisterSentinel(ErrGone, "SHOP_GONE", apperr.ClassNotFound)
}
