package objstore

import (
	"fmt"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A missing object that reaches a request unasked is a fault, on purpose. Every caller that expects a miss asks errors.Is and answers in its own words; what is left is a record pointing at a file the store does not have. NOT_FOUND would answer the shopper the object's key and log it as a warning
func TestAMissingObjectNobodyAskedAboutIsAFault(t *testing.T) {
	err := fmt.Errorf("%w: %s", ErrObjectNotFound, "private/invoices/2026/abc.pdf")
	if apperr.CodeOf(err) != "OBJECT_MISSING" || apperr.ClassOf(err) != apperr.ClassInternal || apperr.IsRefusal(err) {
		t.Errorf("answered %s/%v", apperr.CodeOf(err), apperr.ClassOf(err))
	}
}

// A key that would leave the store's root, and a body that is not the size its upload URL was signed for, are the sender's
func TestABadKeyOrBodyIsInput(t *testing.T) {
	for name, err := range map[string]error{"a key outside the root": checkKey("../etc/passwd"), "a body of the wrong size": errSizeMismatch} {
		if apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
	if apperr.ClassOf(errBadGrant) != apperr.ClassForbidden {
		t.Errorf("a bad upload grant answered %v", apperr.ClassOf(errBadGrant))
	}
}
