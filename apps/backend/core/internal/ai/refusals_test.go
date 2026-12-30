package ai

import (
	"context"
	"errors"
	"strings"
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

// A provider that answers 200 with something that is not JSON - a proxy's error page - is a bad response, not a fault of ours
func TestAProviderAnswerThatIsNotJSONIsABadResponse(t *testing.T) {
	_, url := serve(t, "/v1/messages", "<html>upstream timed out</html>")
	_, err := stubService(t, providerAnthropic, "m", url).Chat(context.Background(), "sys", []ChatMessage{{Role: "user", Text: "hi"}}, 100)
	if apperr.CodeOf(err) != "PROVIDER_BAD_RESPONSE" || apperr.ClassOf(err) != apperr.ClassUnavailable {
		t.Fatalf("answered %s/%v (%v)", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
	if strings.Contains(err.Error(), "invalid character") || !strings.Contains(apperr.Describe(err), "invalid character") {
		t.Errorf("the parser's error belongs in the log, not the message: message %q, log %q", err.Error(), apperr.Describe(err))
	}
}
