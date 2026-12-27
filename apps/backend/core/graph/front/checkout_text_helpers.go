package front

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/checkouttext"
	"github.com/skeletg/skelet/apps/backend/core/internal/delivery"
	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
)

// localizedOptions words the delivery options in the request's locale - the shopper reads them, and placement snapshots the chosen one's name onto the order. The channel's own options take the merchant's translations; the implicit defaults, which nobody could translate, take core's
func (r *Resolver) localizedOptions(ctx context.Context, opts []delivery.Option) []delivery.Option {
	loc := locale.FromContext(ctx)
	if loc == "" || len(opts) == 0 {
		return opts
	}
	out := slices.Clone(opts)
	if out[0].Implicit() {
		for i := range out {
			out[i].Name = checkouttext.Or(delivery.DefaultOptionName(out[i].Kind, loc), out[i].Name)
		}
		return out
	}
	ids := make([]uuid.UUID, len(out))
	for i, o := range out {
		ids[i] = o.ID
	}
	texts := r.CheckoutTextSvc.In(ctx, checkouttext.DeliveryOption, ids, loc)
	for i := range out {
		if t, ok := texts[out[i].ID]; ok {
			out[i].Name = checkouttext.Or(t.Name, out[i].Name)
			out[i].Description = checkouttext.Or(t.Detail, out[i].Description)
		}
	}
	return out
}
