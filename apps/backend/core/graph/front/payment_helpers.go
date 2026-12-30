package front

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/checkouttext"
	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
	"github.com/skeletg/skelet/apps/backend/core/internal/payment"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

// Shared by paymentMethods and Order.paymentInstructions - kept out of a *.resolvers.go so gqlgen regeneration doesn't drop the config import The scope is the caller's: offline instructions are per channel (bank details and pickup wording differ per market), and reading them at the default scope showed every channel the same text
func (r *Resolver) paymentInstructions(ctx context.Context, slug string, scope config.Scope) string {
	if r.ConfigSvc == nil || strings.TrimSpace(slug) == "" {
		return "" // empty is normal - gateway methods carry no instructions
	}
	v := config.String(ctx, r.ConfigSvc, "payment/"+slug+"/instructions", scope)
	return strings.TrimSpace(v)
}

// paymentMethodOptions words the eligible methods for the shopper - the checkout label and an offline method's "how to pay" text, each in the request's locale where the merchant translated it and as the channel has it otherwise
func (r *Resolver) paymentMethodOptions(ctx context.Context, methods []payment.PaymentMethod) []*model.PaymentMethodOption {
	ids := make([]uuid.UUID, len(methods))
	for i, m := range methods {
		ids[i] = m.ID
	}
	texts := r.CheckoutTextSvc.In(ctx, checkouttext.PaymentMethod, ids, locale.FromContext(ctx))
	out := make([]*model.PaymentMethodOption, len(methods))
	for i, m := range methods {
		reg, regErr := payment.GetProvider(m.ProviderSlug)
		t := texts[m.ID]
		instructions := t.Detail
		if instructions == "" {
			instructions = r.paymentInstructions(ctx, m.ProviderSlug, requestConfigScope(ctx))
		}
		out[i] = &model.PaymentMethodOption{
			ProviderSlug: m.ProviderSlug,
			DisplayName:  checkouttext.Or(t.Name, m.DisplayName),
			SortOrder:    m.SortOrder,
			Instructions: instructions,
			IsOffline:    regErr == nil && reg.IsOffline,
		}
	}
	return out
}

// orderPaymentInstructions is the "how to pay" text of an unpaid order - the order's channel's, in the language of whoever is reading the order page
func (r *Resolver) orderPaymentInstructions(ctx context.Context, channelID, slug string, scope config.Scope) string {
	if id, err := uuid.Parse(channelID); err == nil {
		if t, ok := r.CheckoutTextSvc.PaymentMethodIn(ctx, id, slug, locale.FromContext(ctx)); ok && t.Detail != "" {
			return t.Detail
		}
	}
	return r.paymentInstructions(ctx, slug, scope)
}
