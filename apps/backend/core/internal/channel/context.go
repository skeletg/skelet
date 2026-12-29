package channel

import (
	"context"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

type ctxKey struct{}

// WithChannel also tells the log scope which channel the work is for, so every line and error logged under it says so - a global request never gets here and logs none
func WithChannel(ctx context.Context, sv *Channel) context.Context {
	if sv == nil {
		return ctx
	}
	return context.WithValue(applog.With(ctx, "channel_id", sv.ID.String()), ctxKey{}, sv)
}

// The current store, with ok=true when one was resolved for this request - storefront-only resolvers should treat ok=false as a hard STORE_REQUIRED error, while admin paths can ignore it
func FromContext(ctx context.Context) (*Channel, bool) {
	sv, ok := ctx.Value(ctxKey{}).(*Channel)
	return sv, ok && sv != nil
}

// IDFromContext is the current store's id, uuid.Nil outside a storefront request
func IDFromContext(ctx context.Context) uuid.UUID {
	if sv, ok := FromContext(ctx); ok {
		return sv.ID
	}
	return uuid.Nil
}
