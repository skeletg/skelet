// Package httpx holds reusable net/http middlewares that don't belong to a domain - request-id stamping and panic recovery
package httpx

import (
	"context"
	"net/http"
	"regexp"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

const HeaderRequestID = "X-Request-Id"

// A client-supplied id is only honored when it looks like an id - anything else would let a caller
// inject arbitrary bytes into every log line and the response header
var requestIDShape = regexp.MustCompile(`^[A-Za-z0-9._-]{4,64}$`)

// ValidRequestID reports whether an id a caller sent may be used as the request's id. The gRPC surface asks the same question of its metadata
func ValidRequestID(id string) bool { return requestIDShape.MatchString(id) }

// Assigns each request an id, read from X-Request-Id when present and valid and generated otherwise, echoes it in the response header, and opens the request's log scope with it - every line logged with the request's context carries the id from here on
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(HeaderRequestID)
		if !ValidRequestID(id) {
			id = uuid.NewString()
		}
		w.Header().Set(HeaderRequestID, id)

		next.ServeHTTP(w, r.WithContext(applog.WithRequestID(r.Context(), id)))
	})
}

// The one owner of the id is the log scope; this is the name the HTTP layer has always read it by
func RequestIDFromContext(ctx context.Context) string { return applog.RequestID(ctx) }
