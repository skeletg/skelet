package apperr_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestEveryClassHasAConstructor(t *testing.T) {
	cases := []struct {
		name    string
		err     *apperr.Error
		code    string
		class   apperr.Class
		message string
	}{
		{"Invalid", apperr.Invalid("name is required"), "INVALID_INPUT", apperr.ClassValidation, "name is required"},
		{"Invalidf", apperr.Invalidf("at most %d rows", 500), "INVALID_INPUT", apperr.ClassValidation, "at most 500 rows"},
		{"InvalidField", apperr.InvalidField("slug", "slug is taken"), "INVALID_INPUT", apperr.ClassValidation, "slug is taken"},
		{"NotFound", apperr.NotFound("price list"), "NOT_FOUND", apperr.ClassNotFound, "price list not found"},
		{"NotFoundf", apperr.NotFoundf("no price list named %q", "trade"), "NOT_FOUND", apperr.ClassNotFound, `no price list named "trade"`},
		{"Conflict", apperr.Conflict("the order is already shipped"), "CONFLICT", apperr.ClassConflict, "the order is already shipped"},
		{"Conflictf", apperr.Conflictf("order %s is already shipped", "1001"), "CONFLICT", apperr.ClassConflict, "order 1001 is already shipped"},
		{"Unavailable", apperr.Unavailable("search is not configured"), "NOT_CONFIGURED", apperr.ClassUnavailable, "search is not configured"},
		{"Unavailablef", apperr.Unavailablef("%s is not configured", "search"), "NOT_CONFIGURED", apperr.ClassUnavailable, "search is not configured"},
		{"Internal", apperr.Internal("a line with no order"), "INTERNAL", apperr.ClassInternal, "a line with no order"},
		{"Internalf", apperr.Internalf("unknown state %q", "x"), "INTERNAL", apperr.ClassInternal, `unknown state "x"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := apperr.CodeOf(tc.err); got != tc.code {
				t.Errorf("code = %q, want %q", got, tc.code)
			}
			if got := apperr.ClassOf(tc.err); got != tc.class {
				t.Errorf("class = %v, want %v", got, tc.class)
			}
			if got := tc.err.Error(); got != tc.message {
				t.Errorf("message = %q, want %q", got, tc.message)
			}
			if file, line := tc.err.Source(); !strings.HasSuffix(file, "construct_test.go") || line == 0 {
				t.Errorf("origin = %s:%d, want the line in this file that built it", file, line)
			}
		})
	}
}

func TestQuoteIsTheErrorsTextAndNothingForNil(t *testing.T) {
	if got := apperr.Quote(errors.New("invalid character 'x'")); got != "invalid character 'x'" {
		t.Errorf("Quote = %q", got)
	}
	if got := apperr.Quote(nil); got != "" {
		t.Errorf("Quote(nil) = %q", got)
	}
}

func TestInvalidFieldNamesTheInput(t *testing.T) {
	ext := apperr.InvalidField("channelId", "pick a channel").ErrorExtensions()
	if ext["field"] != "channelId" || len(ext) != 1 {
		t.Fatalf("extensions = %v, want only field=channelId", ext)
	}
	if ext := apperr.Invalid("x").ErrorExtensions(); len(ext) != 0 {
		t.Fatalf("an error nobody detailed has extensions %v", ext)
	}
}

func TestBecauseKeepsTheCauseOutOfTheMessage(t *testing.T) {
	cause := errors.New("dial tcp 10.0.0.7:5432: connection refused")
	err := apperr.Invalid("that file could not be read").Because(cause)
	if got := err.Error(); got != "that file could not be read" {
		t.Errorf("message = %q: the cause must not be answered", got)
	}
	if !errors.Is(err, cause) {
		t.Error("errors.Is no longer reaches the cause")
	}
	want := "that file could not be read (cause: dial tcp 10.0.0.7:5432: connection refused)"
	if got := apperr.Describe(err); got != want {
		t.Errorf("Describe = %q, want %q", got, want)
	}
	wrapped := fmt.Errorf("import row 3: %w", err)
	if got := apperr.Describe(wrapped); got != "import row 3: "+want {
		t.Errorf("Describe through a wrapper = %q", got)
	}
	if got := apperr.Describe(cause); got != cause.Error() {
		t.Errorf("Describe of a plain error = %q", got)
	}
	if got := apperr.Invalid("x").Because(nil); got.Error() != "x" || errors.Unwrap(got) != nil {
		t.Errorf("Because(nil) = %v with cause %v", got, errors.Unwrap(got))
	}
}

func TestDescribeFollowsACauseThatHidesItsOwn(t *testing.T) {
	root := errors.New("pq: deadlock detected")
	inner := apperr.Conflict("the stock moved").Because(root)
	outer := apperr.Invalid("the cart could not be priced").Because(inner)
	want := "the cart could not be priced (cause: the stock moved (cause: pq: deadlock detected))"
	if got := apperr.Describe(outer); got != want {
		t.Errorf("Describe = %q, want %q", got, want)
	}
}

func TestBecauseWithNothingElseToSayAnswersTheCode(t *testing.T) {
	err := (&apperr.Error{Code: "X_FAILED", Class: apperr.ClassInternal}).Because(errors.New("secret detail"))
	if got := err.Error(); got != "X_FAILED" {
		t.Errorf("message = %q, want the code and never the cause", got)
	}
}

// A package-level *Error is shared by every request that returns it, so adding a cause or a detail at one call site must not change it for the others
func TestBecauseAndWithLeaveASharedErrorAlone(t *testing.T) {
	shared := apperr.New("SSO_EXPIRED", apperr.ClassAuth, "that sign-in took too long")
	cause := errors.New("state cookie missing")
	derived := shared.Because(cause).With("provider", "okta")

	if errors.Unwrap(shared) != nil || len(shared.ErrorExtensions()) != 0 {
		t.Fatalf("the shared error was changed: cause %v, extensions %v", errors.Unwrap(shared), shared.ErrorExtensions())
	}
	if !errors.Is(derived, shared) {
		t.Error("the derived error no longer matches the shared one")
	}
	if errors.Is(shared, derived) {
		t.Error("the shared error matches one derived from it")
	}
	if apperr.CodeOf(derived) != "SSO_EXPIRED" || apperr.ClassOf(derived) != apperr.ClassAuth {
		t.Errorf("derived answered %s/%v", apperr.CodeOf(derived), apperr.ClassOf(derived))
	}
	if got := derived.ErrorExtensions(); got["provider"] != "okta" {
		t.Errorf("extensions = %v", got)
	}
	if other := apperr.New("SSO_EXPIRED", apperr.ClassAuth, "that sign-in took too long"); errors.Is(derived, other) {
		t.Error("two errors that merely look alike match")
	}
	if file, _ := derived.Source(); !strings.HasSuffix(file, "construct_test.go") {
		t.Errorf("origin = %s", file)
	}
}

func TestDetailAddsAnExtensionToASentinel(t *testing.T) {
	err := apperr.Detail(errFakeConflict, "references", 3)
	if !errors.Is(err, errFakeConflict) {
		t.Fatal("errors.Is no longer matches the sentinel")
	}
	if apperr.CodeOf(err) != "FAKE_CONFLICT" || apperr.ClassOf(err) != apperr.ClassConflict {
		t.Errorf("answered %s/%v, want the sentinel's FAKE_CONFLICT/CONFLICT", apperr.CodeOf(err), apperr.ClassOf(err))
	}
	if err.Error() != errFakeConflict.Error() {
		t.Errorf("message = %q, want the sentinel's", err.Error())
	}
	if got := err.ErrorExtensions()["references"]; got != 3 {
		t.Errorf("references = %v, want 3", got)
	}

	built := apperr.New("CURRENCY_IN_USE", apperr.ClassConflict, "the currency is in use")
	d := apperr.Detail(built, "references", 2)
	if apperr.CodeOf(d) != "CURRENCY_IN_USE" || apperr.ClassOf(d) != apperr.ClassConflict || !errors.Is(d, built) {
		t.Errorf("a sentinel built with New answered %s/%v", apperr.CodeOf(d), apperr.ClassOf(d))
	}
}

type detailedErr struct{}

func (detailedErr) Error() string { return "the total changed" }
func (detailedErr) ErrorExtensions() map[string]any {
	return map[string]any{"total": 1200, "currency": "EUR"}
}

// The presenter asks the first error in the chain that has extensions - and every *Error has the method now, so a wrapper must pass on what it wraps
func TestWrappingDoesNotHideWhatAnErrorSaysAboutItself(t *testing.T) {
	wrapped := apperr.WrapClass(detailedErr{}, apperr.ClassConflict, "order.Service.Place")
	if got := wrapped.ErrorExtensions(); got["total"] != 1200 || got["currency"] != "EUR" {
		t.Fatalf("extensions through WrapClass = %v", got)
	}
	over := wrapped.With("currency", "USD")
	if got := over.ErrorExtensions(); got["total"] != 1200 || got["currency"] != "USD" {
		t.Fatalf("the outer error's own detail should win: %v", got)
	}
}

func helperBuiltError() *apperr.Error { return apperr.NotFound("admin").At(1) }

func TestAtPointsTheOriginAtTheHelpersCaller(t *testing.T) {
	err := helperBuiltError() // the origin is this line
	_, want := apperr.Invalid("the line above this one").Source()
	file, line := err.Source()
	if !strings.HasSuffix(file, "construct_test.go") || line != want-1 {
		t.Errorf("origin = %s:%d, want line %d, where the helper was called", file, line, want-1)
	}
	if apperr.CodeOf(err) != "NOT_FOUND" || err.Error() != "admin not found" {
		t.Errorf("At changed the error: %s %q", apperr.CodeOf(err), err.Error())
	}
}
