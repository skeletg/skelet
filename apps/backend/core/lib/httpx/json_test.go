package httpx

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

func TestWriteJSONAnswersTheStatusWithTheBody(t *testing.T) {
	log := applogtest.Capture(t)
	w := httptest.NewRecorder()

	WriteJSON(w, httptest.NewRequest(http.MethodGet, "/x", nil), http.StatusBadRequest, map[string]string{"error": "bad request"})

	if w.Code != http.StatusBadRequest || w.Header().Get("Content-Type") != "application/json" || strings.TrimSpace(w.Body.String()) != `{"error":"bad request"}` {
		t.Fatalf("got %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if len(log.Records()) != 0 {
		t.Fatalf("want no lines, got:\n%s", log)
	}
}

func TestABodyThatDoesNotEncodeIsA500AndIsLogged(t *testing.T) {
	log := applogtest.Capture(t)
	w := httptest.NewRecorder()

	WriteJSON(w, httptest.NewRequest(http.MethodGet, "/api/thing", nil), http.StatusOK, map[string]any{"f": func() {}})

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("a body that cannot be written must not go out under the handler's 200, got %d", w.Code)
	}
	recs := log.Named("response body did not encode")
	if len(recs) != 1 || recs[0].Level != slog.LevelError || recs[0].Text("path") != "/api/thing" {
		t.Fatalf("want one Error naming the path, got:\n%s", log)
	}
}

// failingReader gives a few bytes, then the store's error
type failingReader struct{ sent bool }

func (f *failingReader) Read(p []byte) (int, error) {
	if !f.sent {
		f.sent = true
		return copy(p, "half"), nil
	}
	return 0, errors.New("object store: connection reset")
}

func TestAStreamTheStoreCutsShortIsLogged(t *testing.T) {
	log := applogtest.Capture(t)
	w := httptest.NewRecorder()

	Stream(w, httptest.NewRequest(http.MethodGet, "/api/files/9", nil), &failingReader{})

	recs := log.Named("response body cut short")
	if w.Body.String() != "half" || len(recs) != 1 || recs[0].Text("path") != "/api/files/9" || recs[0].Text("err") != "object store: connection reset" {
		t.Fatalf("want the half that arrived and one line saying why it stopped, got %q and:\n%s", w.Body.String(), log)
	}
}

func TestAStreamTheClientWalkedAwayFromIsNotNews(t *testing.T) {
	log := applogtest.Capture(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	Stream(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/files/9", nil).WithContext(ctx), &failingReader{})
	Stream(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/files/9", nil), io.NopCloser(strings.NewReader("whole")))

	if len(log.Records()) != 0 {
		t.Fatalf("want no lines, got:\n%s", log)
	}
}
