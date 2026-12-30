package datajob

import "github.com/skeletg/skelet/apps/backend/core/lib/apperr"

// The codes the admin resolvers already answer these with (dataJobError), so the upload route and the runner say the same
func init() {
	apperr.RegisterSentinel(ErrJobNotFound, "DATA_JOB_NOT_FOUND", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrNoArtifact, "DATA_JOB_NO_FILE", apperr.ClassNotFound)
	apperr.RegisterSentinel(ErrNotCancelable, "DATA_JOB_RUNNING", apperr.ClassConflict)
	apperr.RegisterSentinel(ErrNoStorage, "DATA_STORAGE_MISSING", apperr.ClassUnavailable)
	// What a queued import is failed with when whoever queued it may no longer run it - recorded on the job, where the admin reads it
	apperr.RegisterSentinel(ErrActorInactive, "DATA_JOB_ACTOR_INACTIVE", apperr.ClassForbidden)
	apperr.RegisterSentinel(ErrNotPermitted, "DATA_JOB_NOT_PERMITTED", apperr.ClassForbidden)
}
