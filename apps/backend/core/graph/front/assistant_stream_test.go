package front

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/shoptools"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

func streamRequest(method, contentType, body string) *http.Request {
	r := httptest.NewRequest(method, "/api/front/assistant", strings.NewReader(body))
	if contentType != "" {
		r.Header.Set("Content-Type", contentType)
	}
	return r
}

func streamLines(t *testing.T, body string) []map[string]json.RawMessage {
	t.Helper()
	var out []map[string]json.RawMessage
	for line := range strings.SplitSeq(strings.TrimSpace(body), "\n") {
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("line %q isn't JSON: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func TestTheStreamSendsStepsAndTheCartBeforeTheReply(t *testing.T) {
	cart := uuid.New()
	var got streamInput
	h := assistantStream(func(_ context.Context, in streamInput, n shoptools.Notify) (*model.AssistantReply, error) {
		got = in
		n.Step(shoptools.Step{Tool: "search_products", Detail: "mugs"})
		n.Cart(cart)
		return &model.AssistantReply{Reply: "Added two mugs."}, nil
	})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, streamRequest(http.MethodPost, "application/json; charset=utf-8", `{"messages":[{"role":"user","content":"two mugs"}],"page":"/mugs"}`))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/x-ndjson" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, headers %v", w.Code, w.Header())
	}
	if len(got.Messages) != 1 || got.Page == nil || *got.Page != "/mugs" {
		t.Errorf("the turn was asked with %+v", got)
	}
	lines := streamLines(t, w.Body.String())
	if len(lines) != 3 || lines[0]["step"] == nil || lines[1]["cart"] == nil || lines[2]["reply"] == nil {
		t.Fatalf("lines = %s", w.Body.String())
	}
	if !strings.Contains(string(lines[1]["cart"]), cart.String()) {
		t.Errorf("cart line = %s", lines[1]["cart"])
	}
}

func TestTheStreamEndsOnTheErrorCodeTheMutationWouldGive(t *testing.T) {
	for err, want := range map[error]string{shoptools.ErrAssistantLimited: "ASSISTANT_RATE_LIMITED", errors.New("db down"): "INTERNAL"} {
		h := assistantStream(func(context.Context, streamInput, shoptools.Notify) (*model.AssistantReply, error) { return nil, err })
		w := httptest.NewRecorder()
		h.ServeHTTP(w, streamRequest(http.MethodPost, "application/json", `{"messages":[]}`))
		lines := streamLines(t, w.Body.String())
		if w.Code != http.StatusOK || len(lines) != 1 || !strings.Contains(string(lines[0]["error"]), want) {
			t.Errorf("%v: %d %s", err, w.Code, w.Body.String())
		}
	}
}

// The stream passes no presenter, so its failure is logged here or nowhere. It was logged only when the error had no code, which stood for "not a refusal" until every fault got one
func TestAFailedStreamIsLoggedAsAFaultOrARefusal(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		code  string
		level slog.Level
		log   string // what the line has to say, beyond the answer
	}{
		{"a fault with no class", errors.New("db down"), "INTERNAL", slog.LevelError, "db down"},
		{"a fault with a class", apperr.Internal("cart totals do not add up"), "INTERNAL", slog.LevelError, "cart totals do not add up"},
		{"a provider's bad answer", apperr.New("PROVIDER_BAD_RESPONSE", apperr.ClassUnavailable, "ai: the provider's answer is not JSON").Because(errors.New("invalid character '<'")), "PROVIDER_BAD_RESPONSE", slog.LevelError, "invalid character '<'"},
		{"a refusal", shoptools.ErrAssistantLimited, "ASSISTANT_RATE_LIMITED", slog.LevelWarn, ""},
		{"a refusal with a class and no code", apperr.WrapClass(errors.New("too many lines"), apperr.ClassConflict, ""), "CONFLICT", slog.LevelWarn, "too many lines"},
	}
	for _, tc := range cases {
		log := applogtest.Capture(t)
		h := assistantStream(func(context.Context, streamInput, shoptools.Notify) (*model.AssistantReply, error) {
			return nil, tc.err
		})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, streamRequest(http.MethodPost, "application/json", `{"messages":[]}`))

		lines := streamLines(t, w.Body.String())
		var answered streamError
		if len(lines) != 1 || json.Unmarshal(lines[0]["error"], &answered) != nil || answered.Code != tc.code {
			t.Errorf("%s: answered %s, want the code %s", tc.name, w.Body.String(), tc.code)
		}
		records := log.Named("assistant stream failed")
		if len(records) != 1 {
			t.Errorf("%s: logged %d lines, want one:\n%s", tc.name, len(records), log)
			continue
		}
		r := records[0]
		if r.Text("class") == "" || r.Text("class") == apperr.ClassUnknown.String() {
			t.Errorf("%s: logged with class %q", tc.name, r.Text("class"))
		}
		if r.Level != tc.level || r.Text("code") != tc.code || !strings.Contains(r.Text("err"), tc.log) {
			t.Errorf("%s: logged at %v with code %q and err %q, want %v, %q and %q", tc.name, r.Level, r.Text("code"), r.Text("err"), tc.level, tc.code, tc.log)
		}
	}
}

func TestTheStreamRefusesWhatABrowserCouldSendFromAnotherSite(t *testing.T) {
	asked := false
	h := assistantStream(func(context.Context, streamInput, shoptools.Notify) (*model.AssistantReply, error) {
		asked = true
		return &model.AssistantReply{}, nil
	})
	for name, tc := range map[string]struct {
		method, contentType, body string
		want                      int
		code                      string
	}{
		"a GET":             {http.MethodGet, "application/json", "", http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED"},
		"a plain-text form": {http.MethodPost, "text/plain", `{"messages":[]}`, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE"},
		"no content type":   {http.MethodPost, "", `{"messages":[]}`, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE"},
		"not JSON":          {http.MethodPost, "application/json", `{nope`, http.StatusBadRequest, "INVALID_INPUT"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, streamRequest(tc.method, tc.contentType, tc.body))
		if w.Code != tc.want {
			t.Errorf("%s answered %d, want %d", name, w.Code, tc.want)
		}
		// Before the stream starts a refusal is the body every plain endpoint gives, not a line of NDJSON
		var body struct {
			Error struct{ Code, Class, Message string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.Code != tc.code || body.Error.Class != "VALIDATION" || body.Error.Message == "" {
			t.Errorf("%s answered %s, want the error body with %s", name, w.Body, tc.code)
		}
	}
	if asked {
		t.Error("a refused request still asked the assistant")
	}
}
