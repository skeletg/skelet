package apperr_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

var (
	errDocument = errors.New("resolve test: invalid document")
	errDeeper   = errors.New("resolve test: deeper sentinel")
)

func init() {
	apperr.RegisterSentinel(errDocument, "RESOLVE_TEST_DOCUMENT", apperr.ClassConflict)
	apperr.RegisterSentinel(errDeeper, "RESOLVE_TEST_DEEPER", apperr.ClassNotFound)
}

// A type of its own that is a sentinel by its Is method, the way auth.ScopedDenial is ErrForbidden
type documentRefusal struct{ detail error }

func (d documentRefusal) Error() string        { return "refused: " + d.detail.Error() }
func (d documentRefusal) Is(target error) bool { return target == errDocument }
func (d documentRefusal) Unwrap() error        { return d.detail }

// An error is what its outermost classified part says it is. The detail a sentinel is wrapped together with may have a class of its own - a validator's sentence, a cause - and it must not take the sentinel's code away, or a client that branches on the code stops recognising the refusal
func TestTheOutermostClassifiedPartDecidesTheCodeAndTheClass(t *testing.T) {
	detail := apperr.Invalid("block 3 has no type")
	cases := []struct {
		name  string
		err   error
		code  string
		class apperr.Class
	}{
		{"a sentinel wrapped together with a classified detail", fmt.Errorf("%w: %w", errDocument, detail), "RESOLVE_TEST_DOCUMENT", apperr.ClassConflict},
		{"the same, wrapped again on the way up", fmt.Errorf("save page: %w", fmt.Errorf("%w: %w", errDocument, detail)), "RESOLVE_TEST_DOCUMENT", apperr.ClassConflict},
		{"the detail written first", fmt.Errorf("%w: %w", detail, errDocument), "INVALID_INPUT", apperr.ClassValidation},
		{"a joined pair answers as its first", errors.Join(errDocument, detail), "RESOLVE_TEST_DOCUMENT", apperr.ClassConflict},
		{"a type that is the sentinel, around a classified detail", documentRefusal{detail}, "RESOLVE_TEST_DOCUMENT", apperr.ClassConflict},
		{"a classified error with a sentinel as its cause", apperr.New("OUTER", apperr.ClassValidation, "outer").Because(errDocument), "OUTER", apperr.ClassValidation},
		{"a plain wrap of a classified error", fmt.Errorf("load: %w", detail), "INVALID_INPUT", apperr.ClassValidation},
		{"two sentinels answer as the outer one", fmt.Errorf("%w: %w", errDeeper, errDocument), "RESOLVE_TEST_DEEPER", apperr.ClassNotFound},
		{"a detail on a registered sentinel", apperr.Detail(errDocument, "references", 3), "RESOLVE_TEST_DOCUMENT", apperr.ClassConflict},
		{"nothing classified", errors.New("plain"), "", apperr.ClassUnknown},
	}
	for _, tc := range cases {
		if got := apperr.CodeOf(tc.err); got != tc.code {
			t.Errorf("%s: code = %q, want %q", tc.name, got, tc.code)
		}
		if got := apperr.ClassOf(tc.err); got != tc.class {
			t.Errorf("%s: class = %v, want %v", tc.name, got, tc.class)
		}
	}
}

// WrapClass says how an error is to be treated here without renaming it: the class is the wrapper's, the code stays the sentinel's
func TestAWrapThatSetsOnlyTheClassKeepsTheSentinelsCode(t *testing.T) {
	err := apperr.WrapClass(errDocument, apperr.ClassInternal, "resolve.test")
	if got := apperr.CodeOf(err); got != "RESOLVE_TEST_DOCUMENT" {
		t.Errorf("code = %q, want the sentinel's", got)
	}
	if got := apperr.ClassOf(err); got != apperr.ClassInternal {
		t.Errorf("class = %v, want the wrapper's INTERNAL", got)
	}
}

// An error value that cannot be compared (a struct holding a slice) is walked past, not compared and panicked on
type listError struct{ problems []string }

func (l listError) Error() string { return fmt.Sprint(l.problems) }

func TestAnErrorThatCannotBeComparedIsWalkedPast(t *testing.T) {
	err := fmt.Errorf("%w: %w", listError{[]string{"a", "b"}}, errDocument)
	if got := apperr.CodeOf(err); got != "RESOLVE_TEST_DOCUMENT" {
		t.Errorf("code = %q, want the sentinel behind the list", got)
	}
	if got := apperr.ClassOf(listError{[]string{"a"}}); got != apperr.ClassUnknown {
		t.Errorf("class = %v, want UNKNOWN", got)
	}
}

func TestARefusalIsAClassTheCallerCanActOn(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"bad input":              {apperr.Invalid("x"), true},
		"a missing thing":        {apperr.NotFound("order"), true},
		"a state that forbids":   {apperr.Conflict("already shipped"), true},
		"a registered sentinel":  {fmt.Errorf("save: %w", errDocument), true},
		"a broken invariant":     {apperr.Internal("no pricer"), false},
		"a subsystem not wired":  {apperr.Unavailable("search is not configured"), false},
		"an error with no class": {errors.New("pq: connection refused"), false},
		"nothing":                {nil, false},
	} {
		if got := apperr.IsRefusal(tc.err); got != tc.want {
			t.Errorf("%s: IsRefusal = %v, want %v", name, got, tc.want)
		}
	}
}
