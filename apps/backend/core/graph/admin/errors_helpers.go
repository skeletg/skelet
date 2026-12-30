package admin

import (
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Resolver-level error shapes. Bare fmt.Errorf reaches the presenter unclassified, which masks it as INTERNAL and logs it at Error - so a mistyped UUID from the dashboard looked like a server fault.
// These four cover what resolvers actually produce that isn't already a domain sentinel. Each is built for the resolver that called it, so its origin is the resolver's line (At)
// field is a label for the message ("order id", "flow graph"), not always the name of a GraphQL input, so none of them claims extensions.field

// errInvalidID is a malformed identifier in the request (a UUID that won't parse) - the client sent it, so it's VALIDATION. The parse error describes what was sent, so it is quoted into the message
func errInvalidID(field string, err error) error {
	return apperr.New("INVALID_ID", apperr.ClassValidation, said(field+" is not a valid id", apperr.Quote(err))).At(1)
}

// errInvalidInput is a malformed request payload that isn't an identifier - a JSON field that won't decode, a bad token
func errInvalidInput(field string, err error) error {
	return apperr.Invalid(said(field+" is not valid", apperr.Quote(err))).At(1)
}

// The parse error is quoted where the refusal is built, in plain sight of the classification gate
func said(msg, cause string) string {
	if cause == "" {
		return msg
	}
	return msg + ": " + cause
}

// errNotFound is the resolver-side "nothing under this id" answer, for lookups the service reports with a bool rather than a sentinel
func errNotFound(entity string) error {
	return apperr.NotFound(entity).At(1)
}

// errNotConfigured is a subsystem that isn't wired in this deployment (ai, segments, scheduler) - the operation is unavailable, not broken
func errNotConfigured(subsystem string) error {
	return apperr.Unavailable(subsystem + " is not configured").At(1)
}
