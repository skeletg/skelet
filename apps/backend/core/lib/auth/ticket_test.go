package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestADownloadTicketOpensOnlyItsOwnPathBriefly(t *testing.T) {
	keys := testAdminKeys(t)
	admin := &Claims{AdminID: uuid.New(), SessionID: uuid.New(), Email: "ada@example.com"}
	file := "/api/admin/media/file/" + uuid.NewString()
	ticket, err := GenerateDownloadTicket(admin, file, keys, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	expired, _ := GenerateDownloadTicket(admin, file, keys, -time.Second)
	access, _ := GenerateToken(admin.AdminID, admin.SessionID, admin.Email, false, keys, time.Minute)
	other, _ := NewAdminKeys("a-different-admin-secret-0123456789")
	forged, _ := GenerateDownloadTicket(admin, file, other, time.Minute)

	stillThere := func(context.Context, uuid.UUID) (string, bool, bool, error) { return admin.Email, false, true, nil }
	seen := func(method, target string, header http.Header) *Claims {
		var got *Claims
		h := DownloadTicket(keys, stillThere)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got, _ = AdminFromContext(r.Context()) }))
		req := httptest.NewRequest(method, target, nil)
		maps.Copy(req.Header, header)
		AdminMiddleware(keys)(h).ServeHTTP(httptest.NewRecorder(), req)
		return got
	}

	if got := seen(http.MethodGet, file+"?ticket="+ticket, nil); got == nil || got.AdminID != admin.AdminID || got.SessionID != admin.SessionID {
		t.Fatalf("its own path: %+v, want the admin on the session it was minted on", got)
	}
	for name, tc := range map[string]struct{ method, target string }{
		"another file":          {http.MethodGet, "/api/admin/media/file/" + uuid.NewString() + "?ticket=" + ticket},
		"a write":               {http.MethodPost, file + "?ticket=" + ticket},
		"once it has run out":   {http.MethodGet, file + "?ticket=" + expired},
		"signed by another key": {http.MethodGet, file + "?ticket=" + forged},
		"an access token":       {http.MethodGet, file + "?ticket=" + access},
	} {
		if got := seen(tc.method, tc.target, nil); got != nil {
			t.Errorf("%s: signed in as %s", name, got.AdminID)
		}
	}
	// a ticket is no bearer, and the admin surface never takes one as such
	if _, err := ValidateToken(ticket, keys); err == nil {
		t.Error("a download ticket was taken for an access token")
	}
	bearer := &Claims{AdminID: uuid.New()}
	signedIn, _ := GenerateToken(bearer.AdminID, uuid.Nil, "", false, keys, time.Minute)
	if got := seen(http.MethodGet, file+"?ticket="+ticket, http.Header{"Authorization": {"Bearer " + signedIn}}); got == nil || got.AdminID != bearer.AdminID {
		t.Errorf("a request with a bearer was signed in as %+v, want the bearer's admin", got)
	}
}

// The ticket rides in a URL, which is what access logs, proxies and browser history keep - so it names the admin by id and
// says nothing else about them
func TestADownloadTicketCarriesNoPersonalDetail(t *testing.T) {
	keys := testAdminKeys(t)
	admin := &Claims{AdminID: uuid.New(), SessionID: uuid.New(), Email: "ada@example.com", IsSuperuser: true}
	ticket, err := GenerateDownloadTicket(admin, "/api/admin/media/file/"+uuid.NewString(), keys, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(ticket, ".")
	if len(parts) != 3 {
		t.Fatalf("a ticket in %d parts", len(parts))
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "ada@") || claims["email"] != "" {
		t.Errorf("the link carries the admin's email: %s", payload)
	}
	if _, said := claims["is_superuser"]; said {
		t.Errorf("the link says whether the admin is a superuser: %s", payload)
	}
	if claims["admin_id"] != admin.AdminID.String() || claims["session_id"] != admin.SessionID.String() || claims["path"] == "" {
		t.Errorf("the link no longer names its admin, session and path: %s", payload)
	}
}

// What the ticket used to say about its admin was a minute old at best. Who they are is now read when the link is opened
func TestADownloadTicketIsJudgedOnTheAdminAsTheyAreNow(t *testing.T) {
	keys := testAdminKeys(t)
	file := "/api/admin/media/file/" + uuid.NewString()
	minted := &Claims{AdminID: uuid.New(), SessionID: uuid.New(), Email: "old@example.com", IsSuperuser: true}
	ticket, err := GenerateDownloadTicket(minted, file, keys, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// One minted before this change, still inside its minute, with both claims on it
	legacy, err := signWith(jwt.SigningMethodHS256, keys.id, keys.secret, jwtClaims{
		AdminID: minted.AdminID, SessionID: minted.SessionID, Email: minted.Email, IsSuperuser: true,
		Type: "download", Path: file, Subject: minted.AdminID.String(), Audience: jwt.ClaimStrings{audienceDownload},
		IssuedAt: jwt.NewNumericDate(time.Now()), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
	})
	if err != nil {
		t.Fatal(err)
	}

	type standing struct {
		email             string
		superuser, active bool
		err               error
	}
	open := func(ticket string, now standing) (*Claims, int) {
		asked := 0
		lookup := func(_ context.Context, id uuid.UUID) (string, bool, bool, error) {
			asked++
			if id != minted.AdminID {
				t.Errorf("looked up %s, want the ticket's admin", id)
			}
			return now.email, now.superuser, now.active, now.err
		}
		var got *Claims
		h := DownloadTicket(keys, lookup)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got, _ = AdminFromContext(r.Context()) }))
		AdminMiddleware(keys)(h).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, file+"?ticket="+ticket, nil))
		return got, asked
	}

	for name, tk := range map[string]string{"a ticket": ticket, "a ticket from before the change": legacy} {
		got, asked := open(tk, standing{email: "new@example.com", superuser: false, active: true})
		if got == nil || asked != 1 {
			t.Fatalf("%s: signed in as %+v after %d lookups", name, got, asked)
		}
		if got.IsSuperuser {
			t.Errorf("%s: a demoted admin was still let in as a superuser", name)
		}
		if got.Email != "new@example.com" || got.AdminID != minted.AdminID || got.SessionID != minted.SessionID {
			t.Errorf("%s: %+v, want the admin as looked up, on the ticket's session", name, got)
		}

		if got, _ := open(tk, standing{email: "new@example.com", superuser: true, active: true}); got == nil || !got.IsSuperuser {
			t.Errorf("%s: an admin who is a superuser now: %+v", name, got)
		}
		if got, _ := open(tk, standing{email: "new@example.com", superuser: true, active: false}); got != nil {
			t.Errorf("%s: a deactivated admin was signed in", name)
		}
		if got, _ := open(tk, standing{err: errors.New("no such admin")}); got != nil {
			t.Errorf("%s: an admin who can't be found was signed in", name)
		}
	}

	// Nothing is looked up for a link that was never going to open
	expired, _ := GenerateDownloadTicket(minted, file, keys, -time.Second)
	elsewhere, _ := GenerateDownloadTicket(minted, "/api/admin/media/file/"+uuid.NewString(), keys, time.Minute)
	for name, tk := range map[string]string{"expired": expired, "for another file": elsewhere, "not a ticket": "nonsense"} {
		if got, asked := open(tk, standing{email: "new@example.com", active: true}); got != nil || asked != 0 {
			t.Errorf("%s: signed in as %+v after %d lookups", name, got, asked)
		}
	}
}
