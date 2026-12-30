package admin

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// What a resolver's own refusals answer with: a class that is the caller's, a code, the same sentence as before, and an origin that is the resolver's line rather than the helper's
func TestResolverRefusalsCarryAClassAndTheResolversLine(t *testing.T) {
	parse := errors.New("invalid UUID length: 3")
	cases := []struct {
		name    string
		err     error
		code    string
		class   apperr.Class
		message string
	}{
		{"errInvalidID", errInvalidID("order id", parse), "INVALID_ID", apperr.ClassValidation, "order id is not a valid id: invalid UUID length: 3"},
		{"errInvalidID with no cause", errInvalidID("id", nil), "INVALID_ID", apperr.ClassValidation, "id is not a valid id"},
		{"errInvalidInput", errInvalidInput("blocks", errors.New("unexpected end of JSON input")), "INVALID_INPUT", apperr.ClassValidation, "blocks is not valid: unexpected end of JSON input"},
		{"errNotFound", errNotFound("admin"), "NOT_FOUND", apperr.ClassNotFound, "admin not found"},
		{"errNotConfigured", errNotConfigured("scheduler"), "NOT_CONFIGURED", apperr.ClassUnavailable, "scheduler is not configured"},
	}
	for _, tc := range cases {
		if got := apperr.CodeOf(tc.err); got != tc.code {
			t.Errorf("%s: code = %q, want %q", tc.name, got, tc.code)
		}
		if got := apperr.ClassOf(tc.err); got != tc.class {
			t.Errorf("%s: class = %v, want %v", tc.name, got, tc.class)
		}
		if got := tc.err.Error(); got != tc.message {
			t.Errorf("%s: message = %q, want %q", tc.name, got, tc.message)
		}
		ae, _ := apperr.AsAppError(tc.err)
		if file, _ := ae.Source(); filepath.Base(file) != "errors_helpers_test.go" {
			t.Errorf("%s: origin is in %s, want the file that called the helper", tc.name, filepath.Base(file))
		}
	}
}

// The AI provider's own error can name its host and status: the admin is answered a fixed sentence, and the cause is kept for the log
func TestAnAIProviderErrorIsAnsweredWithoutItsCause(t *testing.T) {
	cause := errors.New("POST https://api.provider.test/v1/messages: 529 overloaded")
	err := aiProviderError(cause)
	if apperr.CodeOf(err) != "AI_PROVIDER_ERROR" || apperr.ClassOf(err) != apperr.ClassUnavailable {
		t.Errorf("answered %s/%v", apperr.CodeOf(err), apperr.ClassOf(err))
	}
	if strings.Contains(err.Error(), "provider.test") {
		t.Errorf("the message names the provider: %q", err.Error())
	}
	if !errors.Is(err, cause) || !strings.Contains(apperr.Describe(err), "529 overloaded") {
		t.Errorf("the cause was lost: %q", apperr.Describe(err))
	}
}

// An id an admin's client sent that does not parse is the client's mistake. parseID wrapped the parser's error with %w, so the 440 resolvers that call it answered INTERNAL - logged at Error and reported - for a mistyped id
func TestAnIDThatDoesNotParseIsRefusedAsInput(t *testing.T) {
	bad := "not-a-uuid"
	cases := map[string]func() error{
		"parseID":                 func() error { _, err := parseID(bad, "order"); return err },
		"parseUUIDs":              func() error { _, err := parseUUIDs([]string{bad}); return err },
		"parseOptionalUUIDStrict": func() error { _, err := parseOptionalUUIDStrict(&bad); return err },
		"optionalUUID":            func() error { _, err := optionalUUID(&bad); return err },
	}
	for name, call := range cases {
		err := call()
		if apperr.CodeOf(err) != "INVALID_ID" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
			continue
		}
		ae, _ := apperr.AsAppError(err)
		if file, _ := ae.Source(); filepath.Base(file) != "errors_helpers_test.go" {
			t.Errorf("%s: origin is in %s, want the file that called the helper", name, filepath.Base(file))
		}
	}
	if err := cases["parseID"](); !strings.HasPrefix(err.Error(), "invalid order id: ") {
		t.Errorf("parseID's sentence changed: %q", err.Error())
	}
}
