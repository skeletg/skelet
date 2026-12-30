package apperr

import (
	"fmt"
	"reflect"
	"sync"
)

type registration struct {
	code  string
	class Class
}

var (
	registryMu sync.RWMutex
	registry   = make(map[error]registration)
	// The sentinels in registration order, for a node that says through its Is method which sentinel it is
	registryOrder []error
)

// Call from a package init() so registration is in place before any request is served - it panics on a nil sentinel or a re-registration with a different code or class, which catches typos at boot
func RegisterSentinel(sentinel error, code string, class Class) {
	if sentinel == nil {
		panic("apperr: RegisterSentinel called with nil sentinel")
	}
	if code == "" {
		panic("apperr: RegisterSentinel called with empty code")
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	if existing, ok := registry[sentinel]; ok {
		if existing.code != code || existing.class != class {
			panic(fmt.Sprintf(
				"apperr: sentinel %q already registered as %q/%d; refusing to re-register as %q/%d",
				sentinel, existing.code, existing.class, code, class,
			))
		}
		return
	}
	registry[sentinel] = registration{code: code, class: class}
	registryOrder = append(registryOrder, sentinel)
}

// The code of the outermost part of err that has one: an *Error carrying a code, or a registered sentinel. The tree is walked the way errors.Is walks it - a wrapper before what it wraps, a multi-wrap's branches in the order they were written - so fmt.Errorf("%w: %w", ErrInvalidDocument, detail) answers as ErrInvalidDocument even when the detail has a class of its own.
// It used to be any *Error first and the registry second, which let a classified detail take a sentinel's code away from the client branching on it. "" when nothing matches, which the presenter treats as ClassInternal
func CodeOf(err error) string {
	code := ""
	resolve(err,
		func(e *Error) bool { code = e.Code; return code != "" },
		func(reg registration) { code = reg.code })
	return code
}

func ClassOf(err error) Class { // resolves in the same order as CodeOf, and separately - WrapClass sets a class and no code, so the class is the wrapper's and the code the sentinel's below it
	class := ClassUnknown
	resolve(err,
		func(e *Error) bool { class = e.Class; return class != ClassUnknown },
		func(reg registration) { class = reg.class })
	return class
}

// own reports whether an *Error answered; registered is called with the first sentinel a node is
func resolve(err error, own func(*Error) bool, registered func(registration)) {
	if err == nil {
		return
	}
	registryMu.RLock()
	defer registryMu.RUnlock()
	walk(err, func(node error) bool {
		if ae, ok := node.(*Error); ok && own(ae) { //nolint:errorlint // one node of the walk, which does the unwrapping
			return true
		}
		if reg, ok := registeredAs(node); ok {
			registered(reg)
			return true
		}
		return false
	})
}

// A node is a sentinel when it is that value, or when its own Is method says so (auth.ScopedDenial is ErrForbidden, a Detail is the sentinel it was made from). Its Unwrap is not followed here - what it wraps is the walk's next node
func registeredAs(node error) (registration, bool) {
	if reflect.TypeOf(node).Comparable() { // a struct holding a slice is an error too, and looking one up would panic
		if reg, ok := registry[node]; ok {
			return reg, true
		}
	}
	if is, ok := node.(interface{ Is(error) bool }); ok {
		for _, sentinel := range registryOrder { // in registration order, so a node that is two sentinels always answers as the same one
			if is.Is(sentinel) {
				return registry[sentinel], true
			}
		}
	}
	return registration{}, false
}

func walk(err error, visit func(error) bool) bool {
	for err != nil {
		if visit(err) {
			return true
		}
		switch x := err.(type) { //nolint:errorlint // this is the unwrapping itself
		case interface{ Unwrap() error }:
			err = x.Unwrap()
		case interface{ Unwrap() []error }:
			for _, branch := range x.Unwrap() {
				if walk(branch, visit) {
					return true
				}
			}
			return false
		default:
			return false
		}
	}
	return false
}

// Whether err is the caller's to act on: it has a class, and the class is neither a server fault nor an outage. An error nobody classified is a fault. A code is not the test - apperr.Internal carries one
func IsRefusal(err error) bool {
	switch ClassOf(err) {
	case ClassUnknown, ClassInternal, ClassUnavailable:
		return false
	}
	return true
}

func IsNotFound(err error) bool { return ClassOf(err) == ClassNotFound } // for call sites where a miss is a quiet fallback rather than a propagated failure, as in the catalog services' locale-fallback pattern
