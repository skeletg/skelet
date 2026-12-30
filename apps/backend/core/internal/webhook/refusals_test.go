package webhook

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A fail-closed webhook whose endpoint is failing stops the operation as an outage of that integration: UNAVAILABLE with a code of its own, so it is reported and the storefront does not quote the endpoint's answer
func TestAFailClosedWebhookThatIsDownIsAnOutage(t *testing.T) {
	resetCircuits()
	defer resetCircuits()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	d, _ := dispatcherFor(syncWebhook(srv.URL, FailClosed, 0))
	err := d.dispatchSync(context.Background(), &plainEvent{"test.eventing"})
	if apperr.CodeOf(err) != "WEBHOOK_UNAVAILABLE" || apperr.ClassOf(err) != apperr.ClassUnavailable {
		t.Errorf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}

// An integrator's own veto is not classified yet: whether its reason is the shopper's to read is undecided, so it answers as it always has - a fault, masked on the storefront. This pins that it was left alone on purpose; a decision changes this test with it
func TestAnIntegratorsVetoIsStillUnclassified(t *testing.T) {
	resetCircuits()
	defer resetCircuits()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"reject": true, "reason": "blocked by fraud rules"}`))
	}))
	defer srv.Close()

	d, _ := dispatcherFor(syncWebhook(srv.URL, FailClosed, 0))
	err := d.dispatchSync(context.Background(), &testEvent{eventType: "test.eventing"})
	if err == nil || !strings.Contains(err.Error(), "blocked by fraud rules") {
		t.Fatalf("the veto did not stop the operation with its reason: %v", err)
	}
	if apperr.ClassOf(err) != apperr.ClassUnknown || apperr.IsRefusal(err) {
		t.Errorf("the veto answered %s/%v - classifying it shows the integrator's reason to shoppers, which nobody has decided", apperr.CodeOf(err), apperr.ClassOf(err))
	}
}
