package httpx_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func failing(err error) http.RoundTripper {
	return roundTrip(func(*http.Request) (*http.Response, error) { return nil, err })
}

// get answers the status of what came back, 0 with the error when nothing did
func get(t *testing.T, ctx context.Context, rt http.RoundTripper, url string) (int, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := (&http.Client{Transport: rt}).Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

// A dependency that never answered is down, by name, and asking again can help. http.Client wraps what the transport returned; the outage is still found under it
func TestARequestTheDependencyNeverAnsweredIsItsOutage(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect: connection refused")}
	_, err := get(t, context.Background(), httpx.OutageTransport(apperr.DepSearch, failing(refused)), "http://search.internal:9200/products_en/_search?q=secret")
	if err == nil {
		t.Fatal("a failing transport answered")
	}
	v := apperr.Resolve(context.Background(), fmt.Errorf("search products: %w", err))
	if v.Code != "SEARCH_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepSearch {
		t.Fatalf("resolved to %s/%v (dependency %q)", v.Code, v.Class, v.Dependency)
	}
	if v.Err.ErrorExtensions()["retryable"] != true {
		t.Error("the outage is not marked retryable")
	}
	if v.Err.Op != "GET /products_en/_search" {
		t.Errorf("the call is named %q, want the method and the path without the query", v.Err.Op)
	}
	if _, ok := errors.AsType[net.Error](err); !ok {
		t.Errorf("a client that retries on a net.Error no longer finds one: %v", err)
	}

	// A real closed port, through the real transport
	_, err = get(t, context.Background(), httpx.OutageTransport(apperr.DepStorage, nil), "http://127.0.0.1:1/bucket/key")
	if dep, ok := apperr.DependencyOf(err); !ok || dep != apperr.DepStorage {
		t.Errorf("a closed port answered %v", err)
	}
}

// The transport's own timeout, with the caller still waiting, is the dependency not answering in time
func TestATransportTimeoutUnderALiveRequestIsAnOutage(t *testing.T) {
	slow := roundTrip(func(r *http.Request) (*http.Response, error) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Millisecond) // as a transport that bounds each attempt does
		defer cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	})
	_, err := get(t, context.Background(), httpx.OutageTransport(apperr.DepSearch, slow), "http://search.internal:9200/_cluster/health")
	if v := apperr.Resolve(context.Background(), err); v.Code != "SEARCH_UNAVAILABLE" {
		t.Errorf("resolved to %s, want the outage: a deadline in its cause is the call's own, not the request's", v.Code)
	}
}

func TestWhatIsNotTheDependencysIsPassedOn(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connect: connection refused")}

	// The caller ran out of time, or left
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := get(t, expired, httpx.OutageTransport(apperr.DepSearch, failing(refused)), "http://search.internal:9200/x")
	if _, named := apperr.DependencyOf(err); named {
		t.Errorf("an expired request was named an outage: %v", err)
	}
	if v := apperr.Resolve(expired, err); v.Code != apperr.CodeTimeout {
		t.Errorf("an expired request resolved to %s", v.Code)
	}

	// An error somebody already classified: the address guard refusing a private address is the URL's fault
	guarded := apperr.Invalid("target resolves to a private or internal address")
	_, err = get(t, context.Background(), httpx.OutageTransport(apperr.DepRemoteProvider, failing(fmt.Errorf("guarded dial: %w", guarded))), "http://10.0.0.1/hook")
	if _, named := apperr.DependencyOf(err); named || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("the guard's refusal answered %v", err)
	}

	// An answer, whatever it says
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer srv.Close()
	if status, err := get(t, context.Background(), httpx.OutageTransport(apperr.DepSearch, nil), srv.URL); err != nil || status != http.StatusServiceUnavailable {
		t.Fatalf("a 503 answered %d, %v", status, err)
	}
}
