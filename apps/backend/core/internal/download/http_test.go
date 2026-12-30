package download

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

// A shopper's link fails in three ways they can act on and one they cannot: each has its own code, and only the last is a fault
func TestADownloadThatFailsSaysWhichWay(t *testing.T) {
	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
		level  slog.Level
	}{
		"no such link":      {fmt.Errorf("get: %w", ErrNotFound), http.StatusNotFound, "DOWNLOAD_NOT_FOUND", slog.LevelWarn},
		"past its date":     {ErrExpired, http.StatusGone, "DOWNLOAD_EXPIRED", slog.LevelWarn},
		"used up":           {ErrLimitReached, http.StatusGone, "DOWNLOAD_LIMIT_REACHED", slog.LevelWarn},
		"the database down": {errors.New("pq: connection refused"), http.StatusInternalServerError, "INTERNAL", slog.LevelError},
	} {
		logs := applogtest.Capture(t)
		rec := httptest.NewRecorder()
		writeGrantError(rec, httptest.NewRequest(http.MethodGet, "/download/tok", nil), tc.err)

		var body struct {
			Error struct{ Code, Message string }
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != tc.status || body.Error.Code != tc.code || strings.Contains(rec.Body.String(), "pq:") {
			t.Errorf("%s: %d %s, want %d %s and nothing of the cause", name, rec.Code, rec.Body, tc.status, tc.code)
		}
		if lines := logs.Named("http error"); len(lines) != 1 || lines[0].Level != tc.level {
			t.Errorf("%s: want one line at %v, logged:\n%s", name, tc.level, logs)
		}
	}
}

// Both are answered before the token is looked up, so neither needs the database - and a link hammered past the limit is not logged per hit
func TestADownloadIsRefusedBeforeTheTokenIsLookedUp(t *testing.T) {
	logs := applogtest.Capture(t)
	h := (&Service{}).Handler(nil, func(*http.Request) bool { return false })
	for target, want := range map[string]struct {
		status int
		code   string
	}{
		"/download/":         {http.StatusNotFound, "NOT_FOUND"},
		"/download/a/b":      {http.StatusNotFound, "NOT_FOUND"},
		"/download/anytoken": {http.StatusTooManyRequests, "RATE_LIMITED"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != want.status || !strings.Contains(rec.Body.String(), `"code":"`+want.code+`"`) {
			t.Errorf("%s: %d %s, want %d %s", target, rec.Code, rec.Body, want.status, want.code)
		}
	}
	for _, l := range logs.Named("http error") {
		if l.Text("code") == "RATE_LIMITED" {
			t.Errorf("a rate-limited download was logged:\n%s", logs)
		}
	}
}
