package review

import (
	"context"

	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

// RegisterSubscribers reacts to the review lifecycle. All async - a classification
// or a stale-marking failure must not fail the submission that triggered it.
func RegisterSubscribers(bus *events.Bus, svc *Service, aiEnabled bool) {
	if aiEnabled { // AI moderation: classify each submission async (off the submit hot path) - never changes status - just stores a hint for the human moderator
		bus.Subscribe(EventSubmitted, func(ctx context.Context, e events.Event) error {
			if ev, ok := e.(*Submitted); ok {
				_, err := svc.ClassifyReview(ctx, ev.ReviewID)
				applog.Survived(ctx, err, "review not classified, the moderator sees it without a hint", "review_id", ev.ReviewID)
			}
			return nil
		})
	}
	bus.Subscribe(EventApproved, func(ctx context.Context, e events.Event) error { // Approve/reject changes the live review set → mark the product's summary stale; the review-summary-refresh job regenerates it
		if ev, ok := e.(*Approved); ok {
			applog.Survived(ctx, svc.MarkSummaryStale(ctx, ev.ProductID, ev.ChannelID), "review summary not marked stale", "product_id", ev.ProductID, "channel_id", ev.ChannelID)
		}
		return nil
	})
	bus.Subscribe(EventRejected, func(ctx context.Context, e events.Event) error {
		if ev, ok := e.(*Rejected); ok {
			applog.Survived(ctx, svc.MarkSummaryStale(ctx, ev.ProductID, ev.ChannelID), "review summary not marked stale", "product_id", ev.ProductID, "channel_id", ev.ChannelID)
		}
		return nil
	})
}
