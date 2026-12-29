package cart

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

type stubFiles struct {
	asset FileAsset
	err   error
}

func (s stubFiles) ResolveFileAsset(context.Context, uuid.UUID, uuid.UUID) (FileAsset, error) {
	return s.asset, s.err
}

// Every way a file could be refused reached the shopper as one PRODUCT_OPTION_INVALID. A refusal that carries its own code
// says which it was - not its type, not uploaded for this product, never sent - and what to do about it
func TestAFileRefusalThatNamesItselfReachesTheShopper(t *testing.T) {
	ctx := context.Background()
	id := uuid.New()
	picks := []CartLineOptionInput{{OptionID: uuid.New(), FileAssetID: &id}}

	for _, code := range []string{"MEDIA_TYPE_MISMATCH", "MEDIA_UPLOAD_INVALID", "MEDIA_UPLOAD_NOT_RECEIVED"} {
		svc := &Service{files: stubFiles{err: apperr.New(code, apperr.ClassValidation, "refused")}}
		_, err := svc.resolveOptionFileAssets(ctx, uuid.New(), picks)
		if apperr.CodeOf(err) != code || errors.Is(err, ErrProductOptionInvalid) {
			t.Errorf("a %s refusal reached the shopper as %q", code, apperr.CodeOf(err))
		}
	}

	// A failure that names nothing - the store didn't answer - is still the option's
	svc := &Service{files: stubFiles{err: errors.New("verify uploaded file: connection refused")}}
	if _, err := svc.resolveOptionFileAssets(ctx, uuid.New(), picks); !errors.Is(err, ErrProductOptionInvalid) || apperr.CodeOf(err) != "PRODUCT_OPTION_INVALID" {
		t.Errorf("an unnamed failure: %v (%s), want PRODUCT_OPTION_INVALID", err, apperr.CodeOf(err))
	}

	svc = &Service{files: stubFiles{asset: FileAsset{Filename: "art.pdf", URL: "https://cdn.test/art.pdf"}}}
	got, err := svc.resolveOptionFileAssets(ctx, uuid.New(), picks)
	if err != nil || got[id].URL != "https://cdn.test/art.pdf" {
		t.Errorf("an accepted file: %v, %+v", err, got[id])
	}
}
