package order

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

// CfgCancelUnpaidAfterHours drives the unpaid-orders-cancel job - 0 leaves unpaid orders alone
const CfgCancelUnpaidAfterHours = "sales/orders/cancel_unpaid_after_hours"

func init() {
	config.Register(config.Definition{
		Path: CfgCancelUnpaidAfterHours, Type: config.TypeInt, Default: "0", Label: "Cancel unpaid orders after (hours)",
		Description: "An order placed with a card or another online payment that is still unpaid this many hours later is cancelled, which puts its stock back on sale and returns any gift card or store credit it used. A payment that failed or was abandoned otherwise holds them for good. Orders paid by bank transfer, cash on delivery and other offline methods are left alone, as is any order the payment provider still reports as paid or in progress. 0 never cancels.",
		Check:       checkCancelUnpaidAfterHours,
	})
}

func checkCancelUnpaidAfterHours(value string) error {
	if n, err := strconv.ParseInt(value, 10, 64); err != nil || n < 0 {
		return apperr.Invalid("enter a whole number of hours, or 0 to never cancel")
	}
	return nil
}

// ListStaleUnpaid feeds the unpaid-order sweep - see the job in wiring/jobs.go
func (s *Service) ListStaleUnpaid(ctx context.Context, channelID uuid.UUID, placedBefore time.Time, maxRows int32) ([]Order, error) {
	return s.repo.ListStaleUnpaidOrders(ctx, channelID, placedBefore, maxRows)
}

// CancelUnpaid cancels an order nobody paid for, through the same transition an admin's cancel takes, so its stock and tenders come back the same
// way. Read fresh and refused quietly - false, no error - when the order is no longer what the sweep listed: paid or authorized meanwhile,
// already moving, or with money on the ledger that the status hasn't caught up with
func (s *Service) CancelUnpaid(ctx context.Context, orderID uuid.UUID, afterHours int64) (Order, bool, error) {
	o, err := s.repo.GetOrderByID(ctx, orderID)
	if err != nil {
		return Order{}, false, err
	}
	if o.PaymentStatus != PaymentUnpaid || (o.Status != OrderStatusPending && o.Status != OrderStatusConfirmed) {
		return o, false, nil
	}
	totals, err := s.repo.PaymentTotalsActiveByKind(ctx, orderID)
	if err != nil {
		return Order{}, false, err
	}
	if totals.Authorized > 0 || totals.Captured > 0 {
		return o, false, nil
	}
	cancelled, err := s.updateStatusWithEvent(ctx, o, OrderStatusCancelled, "order_cancelled",
		fmt.Sprintf("Cancelled automatically: still unpaid %d hours after it was placed.", afterHours), "", "")
	if err != nil {
		return Order{}, false, err
	}
	return cancelled, true, nil
}
