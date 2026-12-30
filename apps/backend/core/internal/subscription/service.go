package subscription

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// Caps how many due subscriptions one ProcessDue pass handles, so a large backlog can't hold a tick open indefinitely - the next tick picks up the rest
const dueBatchSize = 200

// The most periods one billing run mints for a subscription - each asks the renewing hooks in turn, and a daily plan after a long outage would otherwise ask hundreds of times in one run. The rest are minted by the following runs
const maxCatchUpPeriods = 31

// cycleAmount is what one period costs - the snapshotted unit price times the subscribed quantity, rounded to cents
func cycleAmount(sub Subscription) int64 {
	if sub.Quantity <= 0 {
		return sub.Price
	}
	return int64(math.Round(float64(sub.Price) * sub.Quantity))
}

// Runs the recurring-billing engine - it starts subscriptions on purchase, through the OrderPlaced subscriber, and advances active ones through billing periods
type Service struct {
	repo   Repository
	tx     *txrunner.Manager
	now    func() time.Time
	orders OrderSubscriptionLookup
	// Publishes lifecycle events for the Synapse activity tracker - nil means none
	bus *events.Bus
	// Collects due invoices for renewal and dunning - nil leaves invoices at 'due'
	charger  RenewalCharger
	settings Settings
}

func NewService(repo Repository, txMgr *txrunner.Manager) *Service {
	return &Service{repo: repo, tx: txMgr, now: time.Now}
}

// Optional - without it, start-on-purchase is disabled
func (s *Service) SetOrderLookup(o OrderSubscriptionLookup) { s.orders = o }

// The first billing boundary after `after` on the schedule anchored at anchor. Month and year boundaries are the anchor
// plus whole intervals, clamped to the month's last day, rather than the previous boundary plus one: chaining lost the
// day for good the first time a short month clamped it - Jan 31 + 1 month is Mar 3 in Go, so a subscription started on
// the 29th-31st skipped a month and drifted. Counted from the anchor, a short month moves only its own boundary:
// Jan 31, Feb 28, Mar 31. Days and weeks have no month to fall off, so they still add to the previous boundary
func nextBoundary(anchor, after time.Time, unit string, count int32) time.Time {
	n := int(count)
	if n <= 0 {
		n = 1
	}
	switch unit {
	case "day":
		return after.AddDate(0, 0, n)
	case "week":
		return after.AddDate(0, 0, 7*n)
	case "year":
		n *= 12
	}
	// UTC both sides, so the day of the month means the same thing whatever zone the values arrived in. An unknown
	// unit falls through as a month, so a misconfigured row still makes progress rather than billing every tick
	anchor, after = anchor.UTC(), after.UTC()
	if after.Before(anchor) {
		return anchor // a trial ends on the anchor - the first renewal is the anchor itself
	}
	ay, am, _ := anchor.Date()
	by, bm, _ := after.Date()
	k := ((by-ay)*12 + int(bm-am)) / n
	for {
		if b := addMonthsClamped(anchor, k*n); b.After(after) {
			return b
		}
		k++
	}
}

// t moved by whole months, keeping its day unless the target month is shorter, in which case its last day
func addMonthsClamped(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m+time.Month(months), 1, 0, 0, 0, 0, t.Location())
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(d, last), t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), t.Location())
}

// Bills every active subscription due as of now and returns how many advanced - each runs in its own row-locked transaction, so concurrent schedulers and customer actions can't double-bill or race period advancement
func (s *Service) ProcessDue(ctx context.Context, now time.Time) (int, error) {
	due, err := s.repo.ListDue(ctx, now, dueBatchSize)
	if err != nil {
		return 0, err
	}
	billed := 0
	for _, d := range due {
		advanced, err := s.billOne(ctx, d.ID, now)
		if err != nil {
			slog.ErrorContext(ctx, "subscription: not billed", "subscription_id", d.ID, "err", err)
		}
		if advanced {
			billed++
		}
	}
	return billed, nil
}

// A renewal's hooks are asked before the billing lock, on a snapshot, so a slow plugin or webhook never holds the row -
// the lock then bills only if nothing moved in between, and the next run asks again if something did. A hook failing
// moves the renewal's next try later, so the rows behind it in the batch are billed meanwhile
func (s *Service) billOne(ctx context.Context, id uuid.UUID, now time.Time) (advanced bool, err error) {
	snap, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return false, err
	}
	if snap.Status != StatusActive || snap.NextBillingAt.After(now) {
		return false, nil
	}
	count, err := s.repo.CountInvoices(ctx, snap.ID)
	if err != nil {
		return false, err
	}
	plan, err := s.planRenewal(ctx, snap, count, now)
	if err != nil {
		if derr := s.repo.DeferRenewal(ctx, id, now); derr != nil {
			return false, errors.Join(err, fmt.Errorf("defer the renewal: %w", derr))
		}
		return false, err
	}
	var minted []plannedPeriod
	err = s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		advanced = false
		minted = nil // reset so a tx retry doesn't double-publish invoices
		r := s.repo.WithTx(t)
		sub, err := r.GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		n, err := r.CountInvoices(ctx, sub.ID)
		if err != nil || n != count || !samePlan(sub, snap) {
			return err
		}
		for _, p := range plan.invoices {
			created, err := r.CreateInvoice(ctx, sub.ID, p.PeriodStart, p.PeriodEnd, p.Amount, sub.CurrencyCode, p.Sequence)
			if err != nil {
				return err
			}
			if created {
				minted = append(minted, p)
			}
		}
		if _, err = r.AdvancePeriod(ctx, sub.ID, plan.start, plan.end, plan.next, plan.anchor); err != nil {
			return err
		}
		advanced = true
		return nil
	})
	if err != nil {
		return false, err
	}
	for _, p := range minted {
		s.publishInvoiced(ctx, snap, p)
	}
	return advanced, nil
}

type renewalPlan struct {
	invoices                 []plannedPeriod
	start, end, next, anchor time.Time
}

// planRenewal is what billing the due periods mints and where the subscription stands after, with every renewing
// hook's say - a skipped period mints nothing, and a delay stops the run there
func (s *Service) planRenewal(ctx context.Context, sub Subscription, count int64, now time.Time) (renewalPlan, error) {
	periods, start, end, next := planBilling(sub, now, count)
	if len(periods) == maxCatchUpPeriods {
		slog.WarnContext(ctx, "subscription is many periods behind, the rest is billed on the next runs", "subscription_id", sub.ID, "max_catch_up", maxCatchUpPeriods)
	}
	plan := renewalPlan{start: start, end: end, next: next, anchor: sub.BillingAnchor}
	seq := int32(count)
	for i, p := range periods {
		ev, err := s.renewing(ctx, sub, p, seq+1, now)
		if err != nil {
			return renewalPlan{}, err
		}
		if ev.DelayUntil != nil {
			plan.start, plan.end, plan.next, plan.anchor = sub.CurrentPeriodStart, *ev.DelayUntil, *ev.DelayUntil, *ev.DelayUntil
			if i > 0 {
				plan.start = periods[i-1].PeriodStart
			}
			break
		}
		if ev.Skip {
			continue
		}
		// Numbered as they're minted, so a skipped period leaves no gap for a later run to collide with
		seq++
		p.Sequence, p.Amount = seq, ev.AmountCents
		plan.invoices = append(plan.invoices, p)
	}
	return plan, nil
}

// samePlan is whether the subscription under the lock still bills the way its snapshot was planned
func samePlan(a, b Subscription) bool {
	return a.Status == b.Status && a.NextBillingAt.Equal(b.NextBillingAt) && a.CurrentPeriodStart.Equal(b.CurrentPeriodStart) &&
		a.CurrentPeriodEnd.Equal(b.CurrentPeriodEnd) && a.BillingAnchor.Equal(b.BillingAnchor) && cycleAmount(a) == cycleAmount(b)
}

type plannedPeriod struct {
	PeriodStart time.Time
	PeriodEnd   time.Time
	Sequence    int32
	Amount      int64
}

func (s *Service) renewing(ctx context.Context, sub Subscription, p plannedPeriod, seq int32, now time.Time) (*Renewing, error) {
	ev := &Renewing{
		SubscriptionID: sub.ID, ChannelID: chanOrNil(sub.ChannelID), CustomerID: sub.CustomerID, ProductID: sub.ProductID,
		SKU: sub.SKU, Quantity: sub.Quantity, Sequence: seq, PeriodStart: p.PeriodStart, PeriodEnd: p.PeriodEnd,
		CurrencyCode: sub.CurrencyCode, AmountCents: cycleAmount(sub), now: now,
	}
	if s.bus != nil {
		if err := s.bus.PublishSync(ctx, ev); err != nil {
			return nil, fmt.Errorf("subscription.renewing: %w", err)
		}
	}
	return ev, nil
}

// Computes the invoices to mint and the resulting current period, numbering after existingInvoices - bill-in-advance, so each elapsed boundary mints one invoice and catches up across periods missed to downtime - Pure, so testable
func planBilling(sub Subscription, now time.Time, existingInvoices int64) (periods []plannedPeriod, newStart, newEnd, newNext time.Time) {
	seq := int32(existingInvoices)
	start, end, next := sub.CurrentPeriodStart, sub.CurrentPeriodEnd, sub.NextBillingAt
	for !next.After(now) && len(periods) < maxCatchUpPeriods {
		ps := end
		pe := nextBoundary(sub.BillingAnchor, ps, sub.IntervalUnit, sub.IntervalCount)
		seq++
		periods = append(periods, plannedPeriod{PeriodStart: ps, PeriodEnd: pe, Sequence: seq})
		start, end, next = ps, pe, pe
	}
	return periods, start, end, next
}

// Stops future billing - customerID is the ownership guard for customer-initiated cancels, and admins pass nil to skip the check
// Idempotent, so cancelling an already-cancelled subscription is a no-op
func (s *Service) Cancel(ctx context.Context, id uuid.UUID, customerID *uuid.UUID) (Subscription, error) {
	sub, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Subscription{}, err
	}
	if customerID != nil {
		if sub.CustomerID == nil || *sub.CustomerID != *customerID {
			return Subscription{}, ErrNotOwned
		}
	}
	if sub.Status == StatusCanceled {
		return sub, nil
	}
	now := s.now()
	out, err := s.repo.SetStatus(ctx, id, StatusCanceled, &now)
	if err == nil {
		s.publishLifecycle(ctx, EventCanceled, out)
	}
	return out, err
}

// Suspends billing without cancelling - the scheduler skips a paused subscription until it resumes. Only a live subscription pauses, so a cancelled one can't come back through pause and resume
func (s *Service) Pause(ctx context.Context, id uuid.UUID) (Subscription, error) {
	sub, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Subscription{}, err
	}
	if sub.Status != StatusActive && sub.Status != StatusPastDue {
		return Subscription{}, ErrNotActive
	}
	out, err := s.repo.SetStatus(ctx, id, StatusPaused, nil)
	if err == nil {
		s.publishLifecycle(ctx, EventPaused, out)
	}
	return out, err
}

// Reactivates a paused subscription - the time spent paused is never billed: a billing date that passed while paused restarts the period now, anchor included, so the next scheduler pass mints one fresh period and later ones count from today
func (s *Service) Resume(ctx context.Context, id uuid.UUID) (Subscription, error) {
	sub, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Subscription{}, err
	}
	if sub.Status != StatusPaused {
		return Subscription{}, ErrNotActive
	}
	now := s.now()
	var out Subscription
	err = s.inTx(ctx, func(r Repository) error {
		if !sub.NextBillingAt.After(now) {
			if _, err := r.AdvancePeriod(ctx, id, now, now, now, now); err != nil {
				return err
			}
		}
		var err error
		out, err = r.SetStatus(ctx, id, StatusActive, nil)
		return err
	})
	if err != nil {
		return Subscription{}, err
	}
	s.publishLifecycle(ctx, EventResumed, out)
	return out, nil
}

// inTx runs fn on a transactional repository, or on the plain one when no tx manager is wired
func (s *Service) inTx(ctx context.Context, fn func(Repository) error) error {
	if s.tx == nil {
		return fn(s.repo)
	}
	return s.tx.InTransaction(ctx, func(t *sql.Tx) error { return fn(s.repo.WithTx(t)) })
}

func (s *Service) Get(ctx context.Context, id uuid.UUID) (Subscription, error) {
	return s.repo.GetByID(ctx, id)
}

func (s *Service) ListForCustomer(ctx context.Context, customerID uuid.UUID) ([]Subscription, error) {
	return s.repo.ListByCustomer(ctx, customerID)
}

// Picks the saved method renewals charge, nil clearing it - ownership is enforced here, while the method row's own ownership is the resolver's job
func (s *Service) SetPaymentMethodForCustomer(ctx context.Context, customerID, id uuid.UUID, paymentMethodID *uuid.UUID) (Subscription, error) {
	sub, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Subscription{}, err
	}
	if sub.CustomerID == nil || *sub.CustomerID != customerID {
		return Subscription{}, ErrNotFound
	}
	return s.repo.SetPaymentMethod(ctx, id, paymentMethodID)
}

func (s *Service) List(ctx context.Context, status string, limit, offset int32) ([]Subscription, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return s.repo.List(ctx, status, limit, offset)
}

func (s *Service) Invoices(ctx context.Context, id uuid.UUID) ([]Invoice, error) {
	return s.repo.ListInvoices(ctx, id)
}
