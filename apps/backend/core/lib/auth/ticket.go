package auth

import (
	"context"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A link an admin's browser opens to save one file straight to disk. It stands in for the bearer a navigation can't carry -
// for that path alone, briefly, on the admin's own session. What they may see is still decided by the route
// It rides in a URL, which is what access logs, proxies and browser history keep, so it names the admin by id and carries
// nothing else about them - who they are and what they may do is read when the link is used
func GenerateDownloadTicket(c *Claims, path string, keys AdminKeys, ttl time.Duration) (string, error) {
	if !keys.configured() {
		return "", ErrNoAdminKey
	}
	return signWith(jwt.SigningMethodHS256, keys.id, keys.secret, jwtClaims{
		AdminID:   c.AdminID,
		SessionID: c.SessionID,
		Type:      "download",
		Path:      path,
		Subject:   c.AdminID.String(),
		Audience:  jwt.ClaimStrings{audienceDownload},
		IssuedAt:  jwt.NewNumericDate(time.Now()),
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
	})
}

// The admin a ticket names, as they are now
type AdminLookup func(ctx context.Context, adminID uuid.UUID) (email string, superuser, active bool, err error)

// Lets a GET with no bearer sign in with a ticket minted for its own path - only on the routes it wraps, and before the
// session guard, which then checks the session the ticket was minted on
// The admin is looked up rather than read off the ticket: one deactivated or no longer there is not signed in, and whether
// they are a superuser is what the database says, whatever an older ticket claims
func DownloadTicket(keys AdminKeys, lookup AdminLookup) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, signedIn := AdminFromContext(r.Context()); !signedIn && r.Method == http.MethodGet {
				if ticket := r.URL.Query().Get("ticket"); ticket != "" {
					if c, err := parseDownloadTicket(ticket, keys); err == nil && c.Path == r.URL.Path {
						if email, superuser, active, err := lookup(r.Context(), c.AdminID); err == nil && active {
							r = r.WithContext(WithAdmin(r.Context(), &Claims{AdminID: c.AdminID, SessionID: c.SessionID, Email: email, IsSuperuser: superuser}))
						}
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

func parseDownloadTicket(tokenStr string, keys AdminKeys) (*jwtClaims, error) {
	c, err := parseWith(tokenStr, audienceDownload, jwt.SigningMethodHS256.Alg(), func(kid string) (any, bool) {
		k, ok := keys.verify[kid]
		return k, ok
	})
	if err != nil {
		return nil, err
	}
	if c.Type != "download" || c.Path == "" {
		return nil, apperr.New("INVALID_TOKEN", apperr.ClassAuth, "not a download ticket")
	}
	return c, nil
}
