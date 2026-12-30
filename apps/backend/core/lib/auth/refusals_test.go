package auth

import (
	"context"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

type emptyBackend struct{ RefreshBackend }

func (emptyBackend) Get(context.Context, string) (uuid.UUID, error) {
	return uuid.Nil, ErrTokenNotFound
}
func (emptyBackend) Consume(context.Context, string) (uuid.UUID, error) {
	return uuid.Nil, ErrTokenNotFound
}

func TestAnUnknownRefreshTokenIsRefusedAsCredentials(t *testing.T) {
	store := NewRefreshStore(emptyBackend{}, nil, "admin")
	_, err := store.Validate(context.Background(), "no-such-token")
	if apperr.CodeOf(err) != "INVALID_REFRESH_TOKEN" || apperr.ClassOf(err) != apperr.ClassAuth {
		t.Errorf("Validate answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
	_, err = store.ValidateAndRevoke(context.Background(), "no-such-token")
	if apperr.CodeOf(err) != "INVALID_REFRESH_TOKEN" || apperr.ClassOf(err) != apperr.ClassAuth {
		t.Errorf("ValidateAndRevoke answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}

// A token signed by the right key for the right audience, but minted as another kind, is refused as a token - not reported as a server fault
func TestATokenOfTheWrongKindIsRefusedAsCredentials(t *testing.T) {
	keys := testAdminKeys(t)
	mint := func(audience, kind string) string {
		t.Helper()
		id := uuid.New()
		tok, err := signWith(jwt.SigningMethodHS256, keys.id, keys.secret, jwtClaims{
			AdminID:   id,
			Type:      kind,
			Subject:   id.String(),
			Audience:  jwt.ClaimStrings{audience},
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		})
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	_, err := parseAdmin(mint(audienceAdmin, "download"), keys)
	if apperr.CodeOf(err) != "INVALID_TOKEN" || apperr.ClassOf(err) != apperr.ClassAuth {
		t.Errorf("a download ticket used as an access token answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
	_, err = parseDownloadTicket(mint(audienceDownload, "admin"), keys)
	if apperr.CodeOf(err) != "INVALID_TOKEN" || apperr.ClassOf(err) != apperr.ClassAuth {
		t.Errorf("an access token used as a download ticket answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}
