package apperr

import (
	"errors"
	"fmt"
	"maps"
)

// What the caller sent is missing, malformed, too long, out of range or unknown: INVALID_INPUT, class VALIDATION. msg is answered verbatim on both surfaces, so it holds fixed wording and the caller's own input only - what went wrong underneath goes in Because
func Invalid(msg string) *Error {
	return &Error{Code: "INVALID_INPUT", Class: ClassValidation, Message: msg, pc: callerPC(2)}
}

func Invalidf(format string, a ...any) *Error {
	return &Error{Code: "INVALID_INPUT", Class: ClassValidation, Message: fmt.Sprintf(format, a...), pc: callerPC(2)}
}

// Invalid, naming the input at fault in extensions.field - the name the GraphQL input gives it, so a form can put the message under its field
func InvalidField(field, msg string) *Error {
	return &Error{Code: "INVALID_INPUT", Class: ClassValidation, Message: msg, ext: map[string]any{"field": field}, pc: callerPC(2)}
}

// The thing the caller named does not exist: NOT_FOUND, "<what> not found". A package with a sentinel for it returns the sentinel instead
func NotFound(what string) *Error {
	return &Error{Code: "NOT_FOUND", Class: ClassNotFound, Message: what + " not found", pc: callerPC(2)}
}

// NotFound with the whole sentence, for a miss that says more than "<what> not found" - which one was asked for, or why it does not count
func NotFoundf(format string, a ...any) *Error {
	return &Error{Code: "NOT_FOUND", Class: ClassNotFound, Message: fmt.Sprintf(format, a...), pc: callerPC(2)}
}

// The state the record is in forbids the request ("already", "not eligible", "cannot while"): CONFLICT
func Conflict(msg string) *Error {
	return &Error{Code: "CONFLICT", Class: ClassConflict, Message: msg, pc: callerPC(2)}
}

func Conflictf(format string, a ...any) *Error {
	return &Error{Code: "CONFLICT", Class: ClassConflict, Message: fmt.Sprintf(format, a...), pc: callerPC(2)}
}

// A subsystem this deployment has not wired or switched on: NOT_CONFIGURED, class UNAVAILABLE. msg is the whole sentence; the storefront surface never shows it
func Unavailable(msg string) *Error {
	return &Error{Code: "NOT_CONFIGURED", Class: ClassUnavailable, Message: msg, pc: callerPC(2)}
}

func Unavailablef(format string, a ...any) *Error {
	return &Error{Code: "NOT_CONFIGURED", Class: ClassUnavailable, Message: fmt.Sprintf(format, a...), pc: callerPC(2)}
}

// A state the code should never be in, said out loud: INTERNAL. It is what makes an unclassified error in a request path a mistake and never a choice
func Internal(msg string) *Error {
	return &Error{Code: "INTERNAL", Class: ClassInternal, Message: msg, pc: callerPC(2)}
}

func Internalf(format string, a ...any) *Error {
	return &Error{Code: "INTERNAL", Class: ClassInternal, Message: fmt.Sprintf(format, a...), pc: callerPC(2)}
}

// Because keeps what went wrong underneath for the log and the reporter and out of the message: Error() still reads as the message alone, errors.Is and errors.As still reach the cause, and Describe gives a log line both
// It returns a copy, so a package-level *Error is never changed by the call sites that use it
func (e *Error) Because(cause error) *Error {
	c := e.derive(callerPC(2))
	c.Cause, c.quiet = cause, cause != nil
	return c
}

// With adds one extension the caller is answered with on both surfaces - a count, a limit, the id of what is in the way. Like Because it returns a copy
func (e *Error) With(key string, v any) *Error {
	c := e.derive(callerPC(2))
	c.ext = make(map[string]any, len(e.ext)+1)
	maps.Copy(c.ext, e.ext)
	c.ext[key] = v
	return c
}

// At moves the origin up the stack: a helper that builds an error for the function that called it passes 1, so the error's origin is that function's line and not the helper's
func (e *Error) At(skip int) *Error {
	return e.derive(callerPC(2 + skip))
}

// Detail is a sentinel plus one extension, for an error that already has its code and class in the registry: apperr.Detail(ErrCurrencyInUse, "references", n) still matches errors.Is(err, ErrCurrencyInUse) and still reads as the sentinel does
func Detail(sentinel error, key string, v any) *Error {
	e := &Error{Cause: sentinel, ext: map[string]any{key: v}, pc: callerPC(2)}
	if ae, ok := AsAppError(sentinel); ok { // a sentinel built with New carries its own code and class, and the registry knows nothing of it
		e.Code, e.Class = ae.Code, ae.Class
	}
	return e
}

func (e *Error) derive(pc uintptr) *Error {
	c := *e
	c.pc = pc
	if c.base == nil {
		c.base = e
	}
	return &c
}

// What the presenter merges into a GraphQL error's extensions: the field and whatever With added, over those of the first error further down the chain that has any - so wrapping an error never hides what it says about itself
func (e *Error) ErrorExtensions() map[string]any {
	var inner map[string]any
	if e.Cause != nil {
		var detailed interface{ ErrorExtensions() map[string]any }
		if errors.As(e.Cause, &detailed) {
			inner = detailed.ErrorExtensions()
		}
	}
	if len(e.ext) == 0 {
		return inner
	}
	out := make(map[string]any, len(e.ext)+len(inner))
	maps.Copy(out, inner)
	maps.Copy(out, e.ext)
	return out
}

// Quote is an error's text for a refusal's message, for the one case where that is right: the error describes what the caller sent - a JSON syntax error, a number that would not parse, a bad date - and not what the system did
// A refusal's message is answered verbatim on both surfaces, so the classification gate refuses an error among its arguments unless it comes through here. That makes each such site a decision someone took, and anything else goes in Because
func Quote(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// Describe is err.Error() plus every cause a Because kept out of it - what a log line and the reporter record, and never what a caller is answered with
func Describe(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	var ae *Error
	for rest := err; errors.As(rest, &ae); rest = ae.Cause {
		if ae.quiet && ae.Cause != nil {
			return s + " (cause: " + Describe(ae.Cause) + ")"
		}
	}
	return s
}
