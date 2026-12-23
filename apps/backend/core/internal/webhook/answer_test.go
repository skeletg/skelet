package webhook

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func deliverTo(t *testing.T, handler http.HandlerFunc) (Delivery, []byte) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	d := &Dispatcher{client: srv.Client()}
	wh := Webhook{ID: uuid.New(), Name: "fraud", TargetURL: srv.URL, PayloadVersion: "1"}
	return d.attemptDelivery(context.Background(), wh, "secret", []byte(`{}`), "order.placing", 1, 500*time.Millisecond)
}

// A sync webhook approves by answering 2xx, with or without a body - so a body that never fully arrives must not be read as one
func TestA2xxIsAnAnswerOnlyOnceItsBodyHasArrived(t *testing.T) {
	t.Run("an empty body approves", func(t *testing.T) {
		delivery, body := deliverTo(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		if !delivery.Success || len(body) != 0 {
			t.Fatalf("success = %v with %d bytes, want an approval", delivery.Success, len(body))
		}
	})

	t.Run("a body cut off mid-way is a failed delivery", func(t *testing.T) {
		delivery, body := deliverTo(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "200")
			_, _ = w.Write([]byte(`{"reject": tr`))
		})
		if delivery.Success || body != nil {
			t.Fatalf("success = %v, body %q - a truncated answer was accepted", delivery.Success, body)
		}
		if delivery.ErrorMessage == nil || !strings.Contains(*delivery.ErrorMessage, "response body") {
			t.Errorf("error = %v, want it to name the response body", delivery.ErrorMessage)
		}
	})

	t.Run("headers and then a stall is a failed delivery", func(t *testing.T) {
		// Holds the body open until the caller gives up on it, and never past the test
		delivery, body := deliverTo(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		})
		if delivery.Success || body != nil {
			t.Fatalf("success = %v, body %q - a stalled answer was accepted as an approval", delivery.Success, body)
		}
	})

	t.Run("a veto longer than the delivery log keeps is still read whole", func(t *testing.T) {
		answer := fmt.Sprintf(`{"reject": true, "reason": %q}`, strings.Repeat("x", 3*maxResponseBodyBytes))
		delivery, body := deliverTo(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(answer)) })
		if !delivery.Success || string(body) != answer {
			t.Fatalf("success = %v with %d of %d bytes", delivery.Success, len(body), len(answer))
		}
		if delivery.ResponseBody == nil || len(*delivery.ResponseBody) != maxResponseBodyBytes {
			t.Errorf("the log kept %d bytes, want %d", len(*delivery.ResponseBody), maxResponseBodyBytes)
		}
	})

	t.Run("an answer too long to read is a failed delivery", func(t *testing.T) {
		delivery, body := deliverTo(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("x", maxAnswerBytes+1)))
		})
		if delivery.Success || body != nil {
			t.Fatalf("success = %v with %d bytes, want a failure", delivery.Success, len(body))
		}
	})

	t.Run("a non-2xx keeps its own error", func(t *testing.T) {
		delivery, _ := deliverTo(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "nope", http.StatusBadGateway) })
		if delivery.Success || delivery.ErrorMessage == nil || !strings.HasPrefix(*delivery.ErrorMessage, "HTTP 502") {
			t.Fatalf("delivery = %+v, want HTTP 502", delivery.ErrorMessage)
		}
	})
}
