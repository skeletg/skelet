package httpx

import (
	"context"
	"errors"
	"net/http"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// OutageTransport wraps the round-tripper every call to one dependency goes through, so that a request the dependency never answered - a refused or reset connection,
// a name that does not resolve, a TLS handshake that failed, the transport's own timeout - comes back as apperr.Outage(dep, "<METHOD> <path>").
// An answer is not its business, whatever the status: the caller reads the response and says what a 503 means for it.
// Three failures are passed on as they came: one under a request whose own context has ended, which is the caller's and not the dependency's; a cancellation nobody
// timed out; and an error that already has a class, as the address guard's refusal of a private address has. The cause stays in the chain, so a client that retries
// on a net.Error still does. Put it outside any transport that gives a request its own timeout, so the context it reads is the caller's
func OutageTransport(dep apperr.Dependency, inner http.RoundTripper) http.RoundTripper {
	if inner == nil {
		inner = http.DefaultTransport
	}
	return outageTransport{dep: dep, inner: inner}
}

type outageTransport struct {
	dep   apperr.Dependency
	inner http.RoundTripper
}

func (t outageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.inner.RoundTrip(req)
	if err == nil {
		return resp, nil
	}
	if apperr.Ended(req.Context()) || errors.Is(err, context.Canceled) || apperr.ClassOf(err) != apperr.ClassUnknown {
		return resp, err
	}
	return nil, apperr.Outage(t.dep, req.Method+" "+req.URL.Path, err)
}
