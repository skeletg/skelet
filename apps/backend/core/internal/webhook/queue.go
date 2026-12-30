package webhook

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/leasequeue"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// Delivers queued async webhooks - the dispatcher enqueues one webhook_queue row per matching webhook, and this worker claims due rows under a short lease with SKIP LOCKED so replicas partition the work, attempts one delivery each, reschedules failures on the retry ladder and parks exhausted rows as dead letters Rows are claimed by pushing next_attempt_at forward, so a crash mid-delivery replays the row after the lease - delivery is at-least-once and receivers must dedupe Unlike an in-memory retry chain this survives restarts between attempts, exposes a dead-letter queue, and makes redelivery possible

const (
	queuePollInterval = 2 * time.Second
	queueBatchSize    = 50
	// The lease must exceed the max per-attempt timeout of 30s, with headroom
	queueLeaseSeconds     = 90
	queueWorkers          = 8
	enqueueDedupRetention = 48 * time.Hour
)

// The first attempt plus one per retry delay
var maxQueueAttempts = int32(1 + len(retryDelays))

type QueueWorker struct {
	svc        *Service
	dispatcher *Dispatcher
	runner     leasequeue.Runner[QueueItem]
}

func NewQueueWorker(svc *Service, dispatcher *Dispatcher) *QueueWorker {
	w := &QueueWorker{svc: svc, dispatcher: dispatcher}
	w.runner = leasequeue.Runner[QueueItem]{
		Name: "webhook", Poll: queuePollInterval, Batch: queueBatchSize, Lease: queueLeaseSeconds, Workers: queueWorkers,
		Claim:   svc.repo.ClaimDueQueue,
		Prepare: w.prepare,
		Hourly: func(ctx context.Context) {
			if _, err := svc.repo.PruneEnqueueDedup(ctx, time.Now().Add(-enqueueDedupRetention)); err != nil {
				slog.ErrorContext(ctx, "webhook: enqueue dedup not pruned", "err", err)
			}
		},
	}
	return w
}

// Overrides the tick - useful for tests
func (w *QueueWorker) SetPollInterval(d time.Duration) {
	if d > 0 {
		w.runner.Poll = d
	}
}

// Polls for due rows until ctx is cancelled - blocks, so run it from a tracked background goroutine
func (w *QueueWorker) Run(ctx context.Context) { w.runner.Run(ctx) }

// Drains everything currently due and returns how many rows it processed
func (w *QueueWorker) RunOnce(ctx context.Context) int { return w.runner.RunOnce(ctx) }

// Loads each webhook a batch names once - many rows usually share one
func (w *QueueWorker) prepare(ctx context.Context, items []QueueItem) func(context.Context, QueueItem) {
	webhooks := map[uuid.UUID]Webhook{}
	for _, item := range items {
		if _, ok := webhooks[item.WebhookID]; ok {
			continue
		}
		if wh, err := w.svc.GetByID(ctx, item.WebhookID); err == nil {
			webhooks[item.WebhookID] = wh
		}
	}
	return func(ctx context.Context, item QueueItem) {
		// The attempt is logged, and recorded, under the request that raised the event
		ctx = applog.With(applog.WithRequestID(ctx, item.RequestID), "item_id", item.ID, "webhook_id", item.WebhookID, "event_type", item.EventType, "attempt", item.Attempts)
		wh, ok := webhooks[item.WebhookID]
		if !ok {
			// The webhook row is gone - the FK cascade should have removed the queue row, but be defensive and drop the item
			slog.WarnContext(ctx, "webhook: queue item's webhook is gone, the item is dropped", "item_id", item.ID, "webhook_id", item.WebhookID)
			applog.Survived(ctx, w.drop(ctx, item.ID), "webhook queue item without a webhook not dropped", "item_id", item.ID, "webhook_id", item.WebhookID)
			return
		}
		w.deliverItem(ctx, item, wh)
	}
}

func (w *QueueWorker) deliverItem(ctx context.Context, item QueueItem, wh Webhook) {
	if !wh.IsActive {
		// Don't spin on a paused webhook - park the row, and re-activating then retrying the dead letter delivers it
		if err := w.park(ctx, item.ID, "webhook inactive"); err != nil {
			slog.ErrorContext(ctx, "webhook: inactive queue item not parked", "item_id", item.ID, "err", err)
		}
		return
	}

	secret, err := w.svc.GetSigningSecret(ctx, wh.ID)
	if err != nil {
		slog.ErrorContext(ctx, "webhook: secret not read", "webhook_id", wh.ID, "err", err)
		w.failItem(ctx, item, "signing secret unavailable")
		return
	}

	delivery, _ := w.dispatcher.attemptDelivery(ctx, wh, secret, []byte(item.Payload), item.EventType, item.Attempts, effectiveTimeout(wh, asyncHTTPTimeout))
	if _, err := w.svc.RecordDelivery(ctx, delivery); err != nil {
		slog.ErrorContext(ctx, "webhook: delivery not recorded", "webhook_id", wh.ID, "err", err)
	}

	if delivery.Success {
		if err := w.drop(ctx, item.ID); err != nil {
			slog.ErrorContext(ctx, "webhook: queue item not completed, it replays after its lease", "item_id", item.ID, "err", err)
		}
		return
	}

	reason := "delivery failed"
	if delivery.ErrorMessage != nil {
		reason = *delivery.ErrorMessage
	}
	w.failItem(ctx, item, reason)
}

// Schedules the next retry, or parks the row as a dead letter once the ladder is exhausted
func (w *QueueWorker) failItem(ctx context.Context, item QueueItem, reason string) {
	delay, retry := leasequeue.Retry(item.Attempts, retryDelays)
	if !retry {
		if err := w.park(ctx, item.ID, reason); err != nil {
			slog.ErrorContext(ctx, "webhook: queue item not marked dead", "item_id", item.ID, "err", err)
		}
		slog.ErrorContext(ctx, "webhook: queue item dead after its last attempt", "item_id", item.ID, "event_type", item.EventType, "attempts", item.Attempts, "reason", reason)
		return
	}
	err := leasequeue.Record(ctx, func(ctx context.Context) error {
		return w.svc.repo.RescheduleQueueItem(ctx, item.ID, time.Now().Add(delay), reason)
	})
	if err != nil {
		slog.ErrorContext(ctx, "webhook: queue item not rescheduled", "item_id", item.ID, "err", err)
	}
}

// What became of a row is written under the loop's statement limit: a row whose outcome cannot be written replays after its lease, and the queue goes on to the next
func (w *QueueWorker) drop(ctx context.Context, id uuid.UUID) error {
	return leasequeue.Record(ctx, func(ctx context.Context) error { return w.svc.repo.DeleteQueueItem(ctx, id) })
}

func (w *QueueWorker) park(ctx context.Context, id uuid.UUID, reason string) error {
	return leasequeue.Record(ctx, func(ctx context.Context) error { return w.svc.repo.MarkQueueItemDead(ctx, id, reason) })
}
