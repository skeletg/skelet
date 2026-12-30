package apperr

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// Dependency names something the process needs and does not own - what an outage is an outage of. Its value is what a log line and a reporter tag carry
type Dependency string

const (
	DepDatabase       Dependency = "database"
	DepCache          Dependency = "cache"
	DepStorage        Dependency = "storage"
	DepMail           Dependency = "mail"
	DepSearch         Dependency = "search"
	DepSignals        Dependency = "signals"
	DepRemoteProvider Dependency = "remote_provider"
	DepAnalytics      Dependency = "analytics"
)

// What an outage of each dependency answers. Written out one by one, so the code table reads them where they are built.
// The sentence is an admin's to read; the storefront surface replaces it, as it does for every UNAVAILABLE
var outages = map[Dependency]*Error{
	DepDatabase:       New("DATABASE_UNAVAILABLE", ClassUnavailable, "the database could not be reached"),
	DepCache:          New("CACHE_UNAVAILABLE", ClassUnavailable, "the cache could not be reached"),
	DepStorage:        New("STORAGE_UNAVAILABLE", ClassUnavailable, "object storage could not be reached"),
	DepMail:           New("MAIL_UNAVAILABLE", ClassUnavailable, "the mail server could not be reached"),
	DepSearch:         New("SEARCH_UNAVAILABLE", ClassUnavailable, "the search cluster could not be reached"),
	DepSignals:        New("SIGNALS_UNAVAILABLE", ClassUnavailable, "Signals could not be reached"),
	DepRemoteProvider: New("REMOTE_PROVIDER_UNAVAILABLE", ClassUnavailable, "the provider could not be reached"),
	DepAnalytics:      New("ANALYTICS_UNAVAILABLE", ClassUnavailable, "the analytics store could not be reached"),
}

// The two codes Resolve names by itself, for a boundary that treats them apart from every other fault
const (
	CodeTimeout          = "TIMEOUT"
	CodeRequestCancelled = "REQUEST_CANCELLED"
)

// What Resolve answers for a request whose time ran out, and for one whose caller left. The codes are written out, not taken from the constants above, so the code table reads them here. Neither is marked retryable: a request that timed out was answered by a server already struggling
var (
	errTimeout   = New("TIMEOUT", ClassUnavailable, "the request took too long")
	errCancelled = New("REQUEST_CANCELLED", ClassUnavailable, "the request was cancelled")
)

// Ended reports whether ctx is over: done, or at its deadline. A seam asks it before it names an outage, and names none when it answers true.
// The deadline is read from the clock as well as from Err because a driver that puts the context's deadline on its socket (go-redis, the ClickHouse client, an SMTP
// conversation) fails with an i/o timeout at that instant, which can be a moment before the context's own timer has fired: by Err alone the request's own time
// running out would read, now and then, as the dependency not answering
func Ended(ctx context.Context) bool {
	if ctx.Err() != nil {
		return true
	}
	deadline, has := ctx.Deadline()
	return has && !time.Now().Before(deadline)
}

// Outage is a dependency that could not be reached, refused the connection or did not answer within the call's own timeout: <DEP>_UNAVAILABLE, class UNAVAILABLE,
// with extensions.retryable since asking again soon can help. call names what was being asked of it - a query, a command, an endpoint - and becomes the Op; cause is for the log.
// It is built at the one place a dependency's calls pass through, and never for a context that has ended: a request out of time is a TIMEOUT, and only Resolve names that
func Outage(dep Dependency, call string, cause error) *Error {
	base, ok := outages[dep]
	if !ok { // a dependency this package has no sentence for still says what it is
		base = &Error{Code: strings.ToUpper(string(dep)) + "_UNAVAILABLE", Class: ClassUnavailable, Message: string(dep) + " could not be reached"}
	}
	e := base.derive(callerPC(2))
	e.Op, e.Cause, e.quiet = call, cause, cause != nil
	e.dep = dep
	e.ext = map[string]any{"retryable": true}
	return e
}

// DependencyOf reports which dependency's outage err is, wherever in its chain Outage built it
func DependencyOf(err error) (Dependency, bool) {
	o := outageIn(err)
	if o == nil {
		return "", false
	}
	return o.dep, true
}

func outageIn(err error) *Error {
	var found *Error
	walk(err, func(node error) bool {
		if ae, ok := node.(*Error); ok && ae.dep != "" { //nolint:errorlint // one node of the walk, which does the unwrapping
			found = ae
			return true
		}
		return false
	})
	return found
}

// Verdict is what an error is, as every boundary answers and logs it
type Verdict struct {
	Code  string // "" when nothing in the chain has one
	Class Class  // ClassUnknown when nothing classified the error: a boundary's own nets come next, and then it is INTERNAL
	// The classified error to read the operation and the origin from, and to hand the reporter. When a rule named the error - the context, a classifier, an outage further down -
	// it is that rule's error wrapping the original; otherwise the first *Error in the chain, and nil when there is none
	Err        *Error
	Dependency Dependency // "" unless an outage
	Abandoned  bool       // the caller went away: nobody reads the answer, and it is no fault
	named      bool
}

// Sentence is what the rule that named the error says in place of the error's own text - "the request took too long" - and "" when the error speaks for itself
func (v Verdict) Sentence() string {
	if !v.named || v.Err == nil {
		return ""
	}
	return v.Err.Message
}

var (
	classifiersMu sync.RWMutex
	classifiers   []func(ctx context.Context, err error) (*Error, bool)
)

// RegisterClassifier adds a rule for errors no code in the chain has classified: a driver's "connection refused" is the database being down, which only the package that knows the driver can tell.
// fn answers the error to answer with - an Outage wrapping err - or false to pass. Call it from a package init(); the rules run in the order they were registered and the first to answer wins
func RegisterClassifier(fn func(ctx context.Context, err error) (*Error, bool)) {
	if fn == nil {
		panic("apperr: RegisterClassifier called with nil")
	}
	classifiersMu.Lock()
	defer classifiersMu.Unlock()
	classifiers = append(classifiers, fn)
}

// Resolve says what err is, in this order:
//
//  1. A class somebody gave it, other than INTERNAL, wins: a refusal stays a refusal, and an outage named at its seam stays that outage.
//  2. The context. When the error's chain or ctx holds a deadline that passed, it is TIMEOUT. When ctx itself is cancelled, the caller has left: REQUEST_CANCELLED, Abandoned -
//     whatever the error's text, since a statement the server stopped for a caller who left comes back as the driver's own error with no context error in it.
//     A context.Canceled in the chain while ctx is still live is somebody's bug, and falls through.
//  3. An outage further down the chain, then the registered classifiers.
//  4. Otherwise what ClassOf and CodeOf say, INTERNAL and unclassified included.
//
// INTERNAL does not win at step 1 on purpose: a service that annotates whatever it was handed stamps INTERNAL on it, and a deadline or an outage wrapped that way must still read as what it is.
// The op such a service added is kept
func Resolve(ctx context.Context, err error) Verdict {
	if err == nil {
		return Verdict{}
	}
	first, _ := AsAppError(err)
	code, class := CodeOf(err), ClassOf(err)

	if class != ClassUnknown && class != ClassInternal {
		v := Verdict{Code: code, Class: class, Err: first}
		if top := classifiedBy(err); top != nil && top.dep != "" {
			v.Dependency = top.dep
		}
		return v
	}

	switch ctxErr := ctx.Err(); {
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(ctxErr, context.DeadlineExceeded):
		return name(errTimeout, err, first)
	case errors.Is(ctxErr, context.Canceled):
		v := name(errCancelled, err, first)
		v.Abandoned = true
		return v
	case ctxErr == nil && Ended(ctx): // at its deadline, a moment before its timer says so: what failed under it failed for want of time
		return name(errTimeout, err, first)
	}

	if o := outageIn(err); o != nil {
		return name(o, err, first)
	}
	classifiersMu.RLock()
	rules := classifiers
	classifiersMu.RUnlock()
	for _, rule := range rules {
		if ae, ok := rule(ctx, err); ok && ae != nil {
			if first != nil && first.Op != "" && first != ae { // the service's own name for the operation, over the seam's name for the call
				ae = ae.derive(ae.pc)
				ae.Op = first.Op
			}
			return Verdict{Code: ae.Code, Class: ae.Class, Err: ae, Dependency: ae.dep, named: true}
		}
	}

	return Verdict{Code: code, Class: class, Err: first}
}

// name answers err as what a rule says it is: the rule's code, class and sentence, the original as the cause for the log, and the op and origin of whoever annotated it on the way up
func name(as *Error, err error, first *Error) Verdict {
	e := as.derive(as.pc)
	e.Cause, e.quiet = err, true
	if first != nil {
		if first.Op != "" {
			e.Op = first.Op
		}
		if first.pc != 0 {
			e.pc = first.pc
		}
	}
	return Verdict{Code: e.Code, Class: e.Class, Err: e, Dependency: e.dep, named: true}
}

// classifiedBy is the *Error that gave err its class: the outermost one that has a class. nil when a registered sentinel did, or nothing
func classifiedBy(err error) *Error {
	var found *Error
	registryMu.RLock()
	defer registryMu.RUnlock()
	walk(err, func(node error) bool {
		if ae, ok := node.(*Error); ok && ae.Class != ClassUnknown { //nolint:errorlint // one node of the walk, which does the unwrapping
			found = ae
			return true
		}
		_, registered := registeredAs(node)
		return registered
	})
	return found
}
