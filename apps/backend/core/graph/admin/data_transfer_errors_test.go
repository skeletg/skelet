package admin

import (
	"fmt"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	"github.com/skeletg/skelet/apps/backend/core/internal/datajob"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// What a transfer is refused with, by the service's own sentinel and by the resolver's sentence for it: the two have to agree, since the upload route and the job runner answer the sentinel and never pass dataJobError.
// A run that has started is the job's state, not the admin's input, and storage that is not configured is the installation's
func TestATransferRefusalHasOneCodeAndClassWhereverItIsMet(t *testing.T) {
	cases := []struct {
		err   error
		code  string
		class apperr.Class
	}{
		{datajob.ErrJobNotFound, "DATA_JOB_NOT_FOUND", apperr.ClassNotFound},
		{datajob.ErrNoArtifact, "DATA_JOB_NO_FILE", apperr.ClassNotFound},
		{datajob.ErrNotCancelable, "DATA_JOB_RUNNING", apperr.ClassConflict},
		{datajob.ErrNoStorage, "DATA_STORAGE_MISSING", apperr.ClassUnavailable},
		{fmt.Errorf("%w %q", dataio.ErrUnknownResource, "ordrs"), "DATA_UNSUPPORTED", apperr.ClassValidation},
		{fmt.Errorf("%w %q", dataio.ErrUnknownFormat, "xls"), "DATA_UNSUPPORTED", apperr.ClassValidation},
		{fmt.Errorf("%w: %s", dataio.ErrNotImportable, "orders"), "DATA_UNSUPPORTED", apperr.ClassValidation},
		{fmt.Errorf("%w: %s", dataio.ErrNotExportable, "redirects"), "DATA_UNSUPPORTED", apperr.ClassValidation},
		{fmt.Errorf("%w: %q is required", dataio.ErrInvalidOption, "from"), "DATA_INVALID_OPTION", apperr.ClassValidation},
	}
	for _, tc := range cases {
		for where, err := range map[string]error{"the sentinel": tc.err, "the resolver": dataJobError(tc.err)} {
			if apperr.CodeOf(err) != tc.code || apperr.ClassOf(err) != tc.class {
				t.Errorf("%s for %q answered %s/%v, want %s/%v", where, tc.err, apperr.CodeOf(err), apperr.ClassOf(err), tc.code, tc.class)
			}
		}
	}
}
