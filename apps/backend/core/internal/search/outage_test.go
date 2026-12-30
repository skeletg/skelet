package search

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/opensearch-project/opensearch-go/v5/opensearchtransport"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func isSearchOutage(t *testing.T, name string, ctx context.Context, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: answered", name)
	}
	v := apperr.Resolve(ctx, fmt.Errorf("search products: %w", err))
	if v.Code != "SEARCH_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepSearch {
		t.Fatalf("%s: resolved to %s/%v (dependency %q): %v", name, v.Code, v.Class, v.Dependency, err)
	}
	if v.Err.ErrorExtensions()["retryable"] != true {
		t.Errorf("%s: the outage is not marked retryable", name)
	}
}

// A cluster that cannot be reached, and one that does not answer inside the client's own budget, are search being down - while the caller is still waiting
func TestAClusterThatGivesNoAnswerIsASearchOutage(t *testing.T) {
	ctx := context.Background()

	down, err := NewClient([]string{"http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	isSearchOutage(t, "a closed port", ctx, down.Ping(ctx))

	slowSrv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer slowSrv.Close()
	slow, err := NewClientWithOptions([]string{slowSrv.URL}, ClientOptions{Timeout: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	isSearchOutage(t, "past the client's budget", ctx, slow.Ping(ctx))

	// Every node marked dead: the client refuses without sending, and it is the same outage
	isSearchOutage(t, "no node left", ctx, fmt.Errorf("perform: %w", opensearchtransport.ErrNoConnections))
}

func TestWhatIsNotTheClustersFaultIsNotASearchOutage(t *testing.T) {
	// The caller ran out of time
	expired, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	down, err := NewClient([]string{"http://127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	err = down.Ping(expired)
	if _, named := apperr.DependencyOf(err); err == nil || named {
		t.Errorf("an expired request answered %v", err)
	}
	if v := apperr.Resolve(expired, err); v.Code != apperr.CodeTimeout {
		t.Errorf("an expired request resolved to %s", v.Code)
	}
	if v := apperr.Resolve(expired, opensearchtransport.ErrNoConnections); v.Code != apperr.CodeTimeout {
		t.Errorf("no node left under an expired request resolved to %s", v.Code)
	}

	// The cluster answering, whatever it says
	refusing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"type":"parsing_exception","reason":"unknown query"},"status":400}`))
	}))
	defer refusing.Close()
	client, err := NewClient([]string{refusing.URL})
	if err != nil {
		t.Fatal(err)
	}
	err = client.Ping(context.Background())
	if dep, named := apperr.DependencyOf(err); err == nil || named {
		t.Errorf("a cluster that answered 400 was answered %v (outage of %q)", err, dep)
	}
}

// The backup tier shedding a read answers the same code, and does not invite the caller straight back: that is the load it is shedding
func TestAShedReadIsSearchUnavailableWithNoRetryMark(t *testing.T) {
	v := apperr.Resolve(context.Background(), fmt.Errorf("browse: %w", ErrFallbackSaturated))
	if v.Code != "SEARCH_UNAVAILABLE" || v.Class != apperr.ClassUnavailable {
		t.Fatalf("resolved to %s/%v", v.Code, v.Class)
	}
	if v.Dependency != "" || (v.Err != nil && v.Err.ErrorExtensions()["retryable"] != nil) {
		t.Errorf("a shed read is marked retryable (dependency %q)", v.Dependency)
	}
}
