package order

import (
	"context"
	"slices"

	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// pricedAhead is what a checkout's shipping, fees and provider tax come to, worked out before the placement transaction opens - each of
// them can be a call to someone else's server, and none of them reads or writes through the transaction.
// It is priced as placement prices when no plugin on the placing chain claims a seam, in the same order: shipping, the fees that may
// follow it, then the tax on both
type pricedAhead struct {
	discount int64 // the discount it was priced on

	shipped         bool // false where nothing prices shipping, and placement leaves it unset
	ship            shippingSelection
	shipmentAmounts []int64

	fees []Fee

	// The tax provider's answer as RemoteTaxSource gives it - the error is a fail_closed provider failing, which refuses the order
	// unless a plugin taxes it instead
	taxCents int64
	taxed    bool
	taxErr   error
}

// Nil when shipping or the fees can't be priced. That is not yet a refusal - a plugin may claim the seam - so placement prices them
// again where it always did, and answers with that error if it comes again
func (s *Service) priceAhead(ctx context.Context, in PlaceOrderInput, cc *checkoutContext, discount int64, ranEngine bool, eval promotion.EvalResult) *pricedAhead {
	a := &pricedAhead{discount: discount}
	switch {
	case len(in.Shipments) > 0 || in.FulfillmentNeed == FulfillmentNone:
		sel, amounts, err := s.selectShipments(ctx, in, cc, discount, ranEngine, eval)
		if err != nil {
			return nil
		}
		a.shipped, a.ship, a.shipmentAmounts = true, sel, amounts
	case s.shipping != nil:
		sel, err := s.resolveShippingCents(ctx, in, cc, discount, ranEngine, eval)
		if err != nil {
			return nil
		}
		a.shipped, a.ship = true, sel
	}
	// The fees are left on the checkout only for as long as the tax provider needs to see them - placement puts them there itself
	defer func() { cc.fees = nil }()
	if err := s.priceFees(ctx, cc, in, discount, a.ship, a.ship.Cents); err != nil {
		return nil
	}
	a.fees = slices.Clone(cc.fees)
	if s.remoteTax != nil {
		a.taxCents, a.taxed, a.taxErr = s.remoteTax.Tax(ctx, remoteTaxInputFromCheckout(cc, discount, a.ship.Cents))
	}
	return a
}

// Whether the placing chain left alone what this was priced on: shipping unclaimed, and the same discount. A plugin's tax doesn't
// change shipping or the fees - it only means the provider's answer goes unused
func (a *pricedAhead) holds(placing *OrderPlacing) bool {
	return a != nil && placing.ShippingCents == nil && placing.DiscountCents == a.discount
}
