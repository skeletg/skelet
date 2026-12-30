package apperr_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func expired(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	t.Cleanup(cancel)
	return ctx
}

func cancelled() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestResolveOfNothingIsNothing(t *testing.T) {
	if v := apperr.Resolve(context.Background(), nil); v.Err != nil || v.Code != "" || v.Abandoned || v.Dependency != "" {
		t.Errorf("no error resolved to %+v", v)
	}
}

func TestARefusalStaysARefusalWhateverTheContext(t *testing.T) {
	refusal := apperr.Invalid("name is required")
	for name, ctx := range map[string]context.Context{"live": context.Background(), "expired": expired(t), "cancelled": cancelled()} {
		v := apperr.Resolve(ctx, fmt.Errorf("save role: %w", refusal))
		if v.Code != "INVALID_INPUT" || v.Class != apperr.ClassValidation || v.Abandoned || v.Sentence() != "" {
			t.Errorf("%s context: a refusal resolved to %s/%v, abandoned %v, sentence %q", name, v.Code, v.Class, v.Abandoned, v.Sentence())
		}
		if !errors.Is(v.Err, refusal) {
			t.Errorf("%s context: the verdict's error is not the refusal", name)
		}
	}
}

func TestADeadlineThatPassedIsATimeout(t *testing.T) {
	driver := errors.New("pq: canceling statement due to user request")
	for name, tc := range map[string]struct {
		ctx context.Context
		err error
	}{
		"in the chain, bare":                 {context.Background(), context.DeadlineExceeded},
		"in the chain, wrapped":              {context.Background(), fmt.Errorf("list products: %w", context.DeadlineExceeded)},
		"in the chain, stamped INTERNAL":     {context.Background(), apperr.WrapClass(context.DeadlineExceeded, apperr.ClassInternal, "catalog.Service.List")},
		"said to be a broken invariant":      {context.Background(), apperr.Internal("the list could not be read").Because(context.DeadlineExceeded)},
		"only the context holds it":          {expired(t), driver},
		"the context, and stamped INTERNAL":  {expired(t), apperr.WrapClass(driver, apperr.ClassInternal, "catalog.Service.List")},
		"the context, the chain says cancel": {expired(t), context.Canceled},
	} {
		v := apperr.Resolve(tc.ctx, tc.err)
		if v.Code != "TIMEOUT" || v.Class != apperr.ClassUnavailable {
			t.Errorf("%s: resolved to %s/%v, want TIMEOUT/UNAVAILABLE", name, v.Code, v.Class)
			continue
		}
		if v.Abandoned || v.Dependency != "" {
			t.Errorf("%s: a timeout is neither abandoned nor an outage: %+v", name, v)
		}
		if v.Sentence() != "the request took too long" {
			t.Errorf("%s: sentence %q", name, v.Sentence())
		}
		if !errors.Is(v.Err, tc.err) {
			t.Errorf("%s: the original is not kept as the cause", name)
		}
		if ext := v.Err.ErrorExtensions(); ext["retryable"] != nil {
			t.Errorf("%s: a timeout is marked retryable: the server that answered it was already struggling", name)
		}
	}
}

// A boundary that treats the two apart compares against the constants, which have to be the codes Resolve answers
func TestTheConstantsAreTheCodesResolveAnswers(t *testing.T) {
	if got := apperr.Resolve(context.Background(), context.DeadlineExceeded).Code; got != apperr.CodeTimeout {
		t.Errorf("a timeout resolves to %q, the constant says %q", got, apperr.CodeTimeout)
	}
	if got := apperr.Resolve(cancelled(), context.Canceled).Code; got != apperr.CodeRequestCancelled {
		t.Errorf("a caller who left resolves to %q, the constant says %q", got, apperr.CodeRequestCancelled)
	}
}

func TestATimeoutKeepsTheOpAndOriginOfWhoeverAnnotatedIt(t *testing.T) {
	wrapped := apperr.WrapClass(context.DeadlineExceeded, apperr.ClassInternal, "catalog.Service.List")
	v := apperr.Resolve(context.Background(), wrapped)
	if v.Err.Op != "catalog.Service.List" {
		t.Errorf("op = %q, want the service's", v.Err.Op)
	}
	_, want := wrapped.Source()
	if _, got := v.Err.Source(); got != want {
		t.Errorf("origin line %d, want the line the service annotated it on (%d)", got, want)
	}
	if got := apperr.Describe(v.Err); got != "catalog.Service.List: the request took too long (cause: catalog.Service.List: context deadline exceeded)" {
		t.Errorf("the log would read %q", got)
	}
}

func TestACallerWhoLeftIsAbandonedWhateverTheErrorSays(t *testing.T) {
	for name, err := range map[string]error{
		"the context's own error":      context.Canceled,
		"the driver's cancel":          errors.New("pq: canceling statement due to user request"),
		"stamped INTERNAL":             apperr.WrapClass(context.Canceled, apperr.ClassInternal, "order.Service.Place"),
		"a status from another server": errors.New("rpc error: code = Canceled desc = context canceled"),
	} {
		v := apperr.Resolve(cancelled(), err)
		if v.Code != "REQUEST_CANCELLED" || v.Class != apperr.ClassUnavailable || !v.Abandoned {
			t.Errorf("%s: resolved to %s/%v, abandoned %v", name, v.Code, v.Class, v.Abandoned)
		}
	}
}

// A cancellation nobody asked for - the request is still being served - is a bug in whatever cancelled, and reads as one
func TestACancellationWhileTheRequestIsLiveFallsThrough(t *testing.T) {
	v := apperr.Resolve(context.Background(), fmt.Errorf("fetch rates: %w", context.Canceled))
	if v.Class != apperr.ClassUnknown || v.Code != "" || v.Abandoned || v.Sentence() != "" {
		t.Errorf("resolved to %q/%v, abandoned %v: want it left unclassified", v.Code, v.Class, v.Abandoned)
	}
	v = apperr.Resolve(context.Background(), apperr.WrapClass(context.Canceled, apperr.ClassInternal, "rates.Fetch"))
	if v.Class != apperr.ClassInternal || v.Abandoned {
		t.Errorf("stamped INTERNAL it resolved to %v, abandoned %v: want INTERNAL", v.Class, v.Abandoned)
	}
}

func TestAnOutageSaysWhatIsDownAndThatAskingAgainCanHelp(t *testing.T) {
	cause := errors.New("dial tcp 10.0.0.5:5432: connect: connection refused")
	out := apperr.Outage(apperr.DepDatabase, "ListProducts", cause)
	if got := out.Error(); got != "ListProducts: the database could not be reached" {
		t.Errorf("message %q: the cause is for the log", got)
	}
	if got := apperr.Describe(out); got != "ListProducts: the database could not be reached (cause: dial tcp 10.0.0.5:5432: connect: connection refused)" {
		t.Errorf("the log would read %q", got)
	}
	if !errors.Is(out, cause) {
		t.Error("the cause cannot be reached through the outage")
	}
	if out.ErrorExtensions()["retryable"] != true {
		t.Errorf("extensions = %v, want retryable", out.ErrorExtensions())
	}

	v := apperr.Resolve(context.Background(), out)
	if v.Code != "DATABASE_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepDatabase || v.Abandoned {
		t.Errorf("resolved to %+v", v)
	}
	if v.Err != out || v.Sentence() != "" {
		t.Error("an outage named at its seam speaks for itself")
	}
	if dep, ok := apperr.DependencyOf(fmt.Errorf("read: %w", out)); !ok || dep != apperr.DepDatabase {
		t.Errorf("DependencyOf = %q, %v", dep, ok)
	}
	if _, ok := apperr.DependencyOf(cause); ok {
		t.Error("an error nobody called an outage has a dependency")
	}
}

func TestEveryDependencyHasItsOwnCode(t *testing.T) {
	for dep, want := range map[apperr.Dependency]string{
		apperr.DepDatabase: "DATABASE_UNAVAILABLE", apperr.DepCache: "CACHE_UNAVAILABLE", apperr.DepStorage: "STORAGE_UNAVAILABLE",
		apperr.DepMail: "MAIL_UNAVAILABLE", apperr.DepSearch: "SEARCH_UNAVAILABLE", apperr.DepSignals: "SIGNALS_UNAVAILABLE",
		apperr.DepRemoteProvider: "REMOTE_PROVIDER_UNAVAILABLE", apperr.DepAnalytics: "ANALYTICS_UNAVAILABLE",
		apperr.Dependency("ledger"): "LEDGER_UNAVAILABLE", // one this package has no sentence for
	} {
		out := apperr.Outage(dep, "", errors.New("down"))
		if out.Code != want || out.Class != apperr.ClassUnavailable || out.Message == "" {
			t.Errorf("%s: %s/%v %q, want %s/UNAVAILABLE and a sentence", dep, out.Code, out.Class, out.Message, want)
		}
	}
}

// A service that annotates whatever it was handed stamps INTERNAL on it. The outage underneath is still the answer, under the service's name for the operation
func TestAnOutageStampedInternalIsStillAnOutage(t *testing.T) {
	out := apperr.Outage(apperr.DepCache, "GET session", errors.New("dial tcp: i/o timeout"))
	v := apperr.Resolve(context.Background(), apperr.WrapClass(fmt.Errorf("load session: %w", out), apperr.ClassInternal, "auth.Service.Session"))
	if v.Code != "CACHE_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepCache {
		t.Fatalf("resolved to %s/%v dependency %q", v.Code, v.Class, v.Dependency)
	}
	if v.Err.Op != "auth.Service.Session" {
		t.Errorf("op = %q, want the service's", v.Err.Op)
	}
	if v.Sentence() != "the cache could not be reached" {
		t.Errorf("sentence %q", v.Sentence())
	}
	if v.Err.ErrorExtensions()["retryable"] != true {
		t.Errorf("extensions = %v, want retryable", v.Err.ErrorExtensions())
	}
	if !errors.Is(v.Err, out) {
		t.Error("the original is not kept as the cause")
	}
}

func TestAnOutageUnderARefusalIsTheRefusal(t *testing.T) {
	out := apperr.Outage(apperr.DepMail, "send", errors.New("dial: refused"))
	v := apperr.Resolve(context.Background(), apperr.Conflict("the invitation was already sent").Because(out))
	if v.Code != "CONFLICT" || v.Dependency != "" {
		t.Errorf("resolved to %s with dependency %q: a refusal stays a refusal", v.Code, v.Dependency)
	}
}

// An outage at its seam is never built for a context that has ended, but one that is wrapped on the way up can meet one: the request ran out of time, and that is what it is told
func TestAnExpiredContextOutranksAnOutageStampedInternal(t *testing.T) {
	out := apperr.Outage(apperr.DepSearch, "search", errors.New("EOF"))
	v := apperr.Resolve(expired(t), apperr.WrapClass(out, apperr.ClassInternal, "search.Service.Query"))
	if v.Code != "TIMEOUT" {
		t.Errorf("resolved to %s, want TIMEOUT", v.Code)
	}
}

type brokenPipe struct{ query string }

func (b brokenPipe) Error() string { return "write: broken pipe" }

func TestARegisteredClassifierNamesWhatNothingElseDid(t *testing.T) {
	apperr.RegisterClassifier(func(_ context.Context, err error) (*apperr.Error, bool) {
		var bp brokenPipe
		if !errors.As(err, &bp) {
			return nil, false
		}
		return apperr.Outage(apperr.DepDatabase, bp.query, err), true
	})

	v := apperr.Resolve(context.Background(), fmt.Errorf("scan: %w", brokenPipe{query: "GetOrder"}))
	if v.Code != "DATABASE_UNAVAILABLE" || v.Dependency != apperr.DepDatabase || v.Err.Op != "GetOrder" {
		t.Errorf("resolved to %s, dependency %q, op %q", v.Code, v.Dependency, v.Err.Op)
	}
	if v.Sentence() != "the database could not be reached" {
		t.Errorf("sentence %q", v.Sentence())
	}

	v = apperr.Resolve(context.Background(), apperr.WrapClass(brokenPipe{query: "GetOrder"}, apperr.ClassInternal, "order.Service.Get"))
	if v.Code != "DATABASE_UNAVAILABLE" || v.Err.Op != "order.Service.Get" {
		t.Errorf("stamped INTERNAL: resolved to %s, op %q - want the outage under the service's op", v.Code, v.Err.Op)
	}

	if v := apperr.Resolve(context.Background(), apperr.NotFound("order").Because(brokenPipe{})); v.Code != "NOT_FOUND" {
		t.Errorf("a refusal reached the classifier: %s", v.Code)
	}
	if v := apperr.Resolve(expired(t), brokenPipe{}); v.Code != "TIMEOUT" {
		t.Errorf("an expired context reached the classifier: %s", v.Code)
	}
}

func TestAnErrorNobodyClassifiedIsLeftForTheBoundary(t *testing.T) {
	v := apperr.Resolve(context.Background(), errors.New("boom"))
	if v.Class != apperr.ClassUnknown || v.Code != "" || v.Err != nil || v.Sentence() != "" {
		t.Errorf("resolved to %+v", v)
	}
	wrapped := apperr.WrapClass(errors.New("boom"), apperr.ClassInternal, "x.Y")
	if v := apperr.Resolve(context.Background(), wrapped); v.Class != apperr.ClassInternal || v.Err != wrapped {
		t.Errorf("stamped INTERNAL it resolved to %+v", v)
	}
}

// A context at its deadline whose own timer has not fired yet: Err is still nil, and the clock says its time is up. A driver that put that deadline on its socket
// fails at this very instant
type atItsDeadline struct{ context.Context }

func (atItsDeadline) Deadline() (time.Time, bool) { return time.Now().Add(-time.Millisecond), true }

func TestAContextIsEndedWhenItIsDoneOrAtItsDeadline(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	inTime, done := context.WithTimeout(context.Background(), time.Hour)
	defer done()
	for name, tc := range map[string]struct {
		ctx  context.Context
		want bool
	}{
		"no deadline, still running":                 {context.Background(), false},
		"a deadline an hour off":                     {inTime, false},
		"cancelled":                                  {cancelled, true},
		"past its deadline":                          {expired(t), true},
		"at its deadline, before its timer has said": {atItsDeadline{context.Background()}, true},
	} {
		if got := apperr.Ended(tc.ctx); got != tc.want {
			t.Errorf("%s: Ended = %v, want %v", name, got, tc.want)
		}
	}
	if err := (atItsDeadline{context.Background()}).Err(); err != nil {
		t.Fatalf("the fixture is already done (%v): it proves nothing about the instant before", err)
	}
}
