package httpx

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// WriteJSON answers status with v as its JSON body.
// A value that does not encode is a bug in the handler: it is logged, and the caller's status is not sent with half a body - the answer is a 500. A write that fails means the client has gone, and there is nobody left to tell
func WriteJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		slog.ErrorContext(r.Context(), "response body did not encode", "path", r.URL.Path, "err", err)
		e, _, _ := errorFieldsOf(r.Context(), apperr.Internal("response body did not encode"))
		writeErrorBody(w, r, http.StatusInternalServerError, e)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(body, '\n'))
}

// Stream copies a stored body to the client. Headers and status are out by the time the first byte is, so a copy that stops short cannot change the answer: it is logged, unless the client is the one that left
func Stream(w http.ResponseWriter, r *http.Request, body io.Reader) {
	if _, err := io.Copy(w, body); err != nil && r.Context().Err() == nil {
		slog.WarnContext(r.Context(), "response body cut short", "path", r.URL.Path, "err", err)
	}
}
