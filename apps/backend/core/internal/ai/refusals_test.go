package ai

import (
	"context"
	"errors"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// What an admin hands the image describer that is not a usable image is theirs to correct, and is refused before any provider is asked
func TestAnImageThatCannotBeDescribedIsInput(t *testing.T) {
	svc := &Service{}
	for name, tc := range map[string]struct {
		mime  string
		image []byte
	}{
		"no bytes":     {"image/png", nil},
		"not an image": {"application/pdf", []byte("%PDF")},
		"too large":    {"image/png", make([]byte, maxImageBytes+1)},
	} {
		_, err := svc.GenerateAltText(context.Background(), tc.mime, tc.image)
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}

// A text the embedding provider refuses is still ErrEmbeddingRefused - the pass skips that text and goes on - even though the provider's answer inside it now has a class of its own
func TestARefusedEmbeddingKeepsItsCode(t *testing.T) {
	err := error(refused{apperr.New("AI_PROVIDER_ERROR", apperr.ClassUnavailable, "ai: embeddings 400 from api.provider.test: too long")})
	if !errors.Is(err, ErrEmbeddingRefused) || apperr.CodeOf(err) != "AI_EMBEDDING_REFUSED" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("answered %s/%v", apperr.CodeOf(err), apperr.ClassOf(err))
	}
}
