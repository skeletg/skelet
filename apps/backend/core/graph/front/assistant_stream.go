package front

import (
	"context"
	"encoding/json"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/shoptools"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

type streamStep struct {
	Tool   string `json:"tool"`
	Detail string `json:"detail"`
}

type streamError struct {
	Code string `json:"code"`
}

type streamCart struct {
	ID string `json:"id"`
}

type streamLine struct {
	Step  *streamStep           `json:"step,omitempty"`
	Cart  *streamCart           `json:"cart,omitempty"`
	Reply *model.AssistantReply `json:"reply,omitempty"`
	Error *streamError          `json:"error,omitempty"`
}

type streamInput struct {
	Messages     []*model.AssistantMessage `json:"messages"`
	CartID       *string                   `json:"cartId"`
	Page         *string                   `json:"page"`
	Conversation *string                   `json:"conversationId"`
}

type askFunc func(ctx context.Context, in streamInput, notify shoptools.Notify) (*model.AssistantReply, error)

// AssistantStream answers askShopAssistant's input as NDJSON: a step line as each tool call starts, a cart line when the turn makes a guest a cart, then the reply or the error code the mutation would have answered with
func AssistantStream(shop *shoptools.Service) http.Handler {
	return assistantStream(func(ctx context.Context, in streamInput, notify shoptools.Notify) (*model.AssistantReply, error) {
		return askAssistant(ctx, shop, in.Messages, in.CartID, in.Page, in.Conversation, notify)
	})
}

// streamFailure is the code a failed turn answers with and the level it is logged at. The mutation's failure goes through the presenter, which writes its line; a stream's passes none, so the handler writes the same one - Error for a fault, which is what reaches the reporter, Warn for a refusal.
// A fault is told by its class. It used to be told by having no code, and since every fault got one a failed stream was answered and never logged
func streamFailure(err error) (code string, level slog.Level) {
	code = apperr.CodeOf(err)
	if !apperr.IsRefusal(err) {
		if code == "" {
			code = "INTERNAL"
		}
		return code, slog.LevelError
	}
	if code == "" { // a refusal that names no code still answers what it is, not a server fault
		code = apperr.ClassOf(err).String()
	}
	return code, slog.LevelWarn
}

func assistantStream(ask askFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			httpx.MethodNotAllowed(w, r)
			return
		}
		// A JSON body makes a browser ask first, so another site can't post here from its visitors' browsers and spend the store's allowance
		if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
			httpx.Refuse(w, r, http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", apperr.ClassValidation, "send the body as application/json")
			return
		}
		var in streamInput
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.Invalid("a JSON body with messages is required").Because(err))
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		flush := http.NewResponseController(w)
		enc := json.NewEncoder(w)
		send := func(line streamLine) {
			if err := enc.Encode(line); err == nil {
				_ = flush.Flush()
			}
		}
		reply, err := ask(r.Context(), in, shoptools.Notify{
			Step: func(s shoptools.Step) { send(streamLine{Step: &streamStep{Tool: s.Tool, Detail: s.Detail}}) },
			Cart: func(id uuid.UUID) { send(streamLine{Cart: &streamCart{ID: id.String()}}) },
		})
		if err != nil {
			code, level := streamFailure(err)
			class := apperr.ClassOf(err)
			if class == apperr.ClassUnknown { // as the presenter records it: nothing is logged as unknown
				class = apperr.ClassInternal
			}
			attrs := []any{"surface", "front", "code", code, "class", class.String(), "err", apperr.Describe(err)}
			if ae, ok := apperr.AsAppError(err); ok {
				if file, line := ae.Source(); line > 0 {
					attrs = append(attrs, "origin", filepath.Base(file)+":"+strconv.Itoa(line))
				}
			}
			slog.Default().Log(r.Context(), level, "assistant stream failed", attrs...)
			send(streamLine{Error: &streamError{Code: code}})
			return
		}
		send(streamLine{Reply: reply})
	})
}
