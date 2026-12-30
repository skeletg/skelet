package wiring

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/order"
	paymentpkg "github.com/skeletg/skelet/apps/backend/core/internal/payment"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

// Per channel and per pass, so a backlog on one shop is worked down over a few passes without starving the others
const unpaidCancelPerChannel = 200

// CancelStaleUnpaidOrders is the unpaid-orders-cancel job, exported so the e2e suite can run it on demand. Placement holds stock and spends gift
// cards, store credit and coupons before the payment is attempted, so an order whose card was declined or whose shopper walked away from the
// bank's page holds them until someone cancels it. Off until a channel sets the hours
func CancelStaleUnpaidOrders(ctx context.Context, channels []uuid.UUID, cfg intSettings, orders *order.Service, payments *paymentpkg.Service, now time.Time) error {
	return eachChannel(channels, func(ch uuid.UUID) error {
		hours, err := cfg.GetInt(ctx, order.CfgCancelUnpaidAfterHours, config.Scope{Kind: config.ScopeChannel, ChannelID: &ch})
		if err != nil || hours <= 0 {
			return err
		}
		stale, err := orders.ListStaleUnpaid(ctx, ch, now.Add(-time.Duration(hours)*time.Hour), unpaidCancelPerChannel)
		if err != nil {
			return err
		}
		for _, o := range stale {
			if !abandonedAtTheGateway(ctx, orders, payments, o) {
				continue
			}
			if _, _, err := orders.CancelUnpaid(ctx, o.ID, hours); err != nil {
				slog.ErrorContext(ctx, "unpaid orders: order not cancelled", "order_id", o.ID, "err", err) // one order a subscriber refuses to cancel must not stall the rest
			}
		}
		return nil
	})
}

// Whether an unpaid order is one the sweep may cancel. An offline method is the shop's to chase - a bank transfer can take longer than any
// timeout - and a provider that is no longer registered can't be asked, so both are left. A gateway that can be asked is asked first: what it
// reports as held, taken or still in progress is settled onto the order and the order kept, and an outage leaves it for the next pass
func abandonedAtTheGateway(ctx context.Context, orders *order.Service, payments *paymentpkg.Service, o order.Order) bool {
	reg, err := paymentpkg.GetProvider(o.PaymentProvider)
	if err != nil || reg.IsOffline {
		return false
	}
	if o.PaymentReference == "" {
		return true // nothing was ever started at the gateway - a declined card, or a form never submitted
	}
	res, err := payments.SyncPayment(ctx, o.PaymentProvider, paymentpkg.SyncPaymentRequest{
		OrderID:           o.ID,
		ChannelID:         o.ChannelID,
		ProviderReference: o.PaymentReference,
	})
	if errors.Is(err, paymentpkg.ErrSyncUnsupported) {
		return true // its webhooks are the only word there will be, and none came
	}
	if err != nil {
		slog.ErrorContext(ctx, "unpaid orders: provider could not be asked about an order", "order_id", o.ID, "provider", o.PaymentProvider, "err", err)
		return false
	}
	if res.State == paymentpkg.PaymentStatePending {
		return false
	}
	if paymentSyncActionFor(res.State) == syncNothing {
		return true
	}
	if err := applyPaymentSync(ctx, orders, o, res); err != nil {
		slog.ErrorContext(ctx, "unpaid orders: order not settled", "order_id", o.ID, "err", err)
	}
	return false
}
