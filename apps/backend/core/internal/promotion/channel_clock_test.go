package promotion_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
)

// The schedule condition reads the channel's timezone off the context, so something has to put it there: the engine, for a cart
// and an order, and the offers list. Without it a Berlin store's "Saturdays only" rule starts at midnight UTC
func TestAScheduleRunsOnTheChannelsClock(t *testing.T) {
	// Friday 23:30 in UTC and Friday evening in New York, already Saturday in Berlin
	defer promotion.PinNowForTest(time.Date(2026, 8, 7, 23, 30, 0, 0, time.UTC))()
	berlin, newYork := uuid.New(), uuid.New()
	repo := newFakeRepo()
	ruleID := uuid.New()
	repo.rules = []promotion.Rule{{ID: ruleID, Slug: "saturdays", Name: "Saturdays", PublicLabel: "Saturday deal", IsActive: true}}
	repo.conditions[ruleID] = []promotion.Condition{{ID: uuid.New(), RuleID: ruleID, Type: "core.schedule", Params: json.RawMessage(`{"days":[6]}`)}}
	repo.actions[ruleID] = []promotion.Action{{ID: uuid.New(), RuleID: ruleID, Type: "core.fixed_off_subtotal", Params: json.RawMessage(`{"cents": 1000}`)}}

	svc := promotion.NewService(repo)
	svc.SetChannelTimezone(func(_ context.Context, channelID uuid.UUID) string {
		return map[uuid.UUID]string{berlin: "Europe/Berlin", newYork: "America/New_York"}[channelID]
	})
	for _, c := range []struct {
		name    string
		channel *uuid.UUID
		on      bool
	}{
		{"the Berlin store, where it is Saturday", &berlin, true},
		{"the New York store, where it is still Friday", &newYork, false},
		{"no channel reads UTC, where it is still Friday", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, err := svc.EvaluateCart(context.Background(), promotion.CartEvalInput{
				CartID: uuid.New(), ChannelID: c.channel, SubtotalCents: 5000,
				Lines: []promotion.CartLineView{{LineID: uuid.New(), UnitPriceCents: 5000, Quantity: 1}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := res.Result.Ledger.SubtotalDiscountCents() > 0; got != c.on {
				t.Errorf("the cart is discounted = %v, want %v", got, c.on)
			}
			if c.channel == nil {
				return // the offers list is a store's
			}
			offers, err := svc.PublicPromotions(context.Background(), promotion.Audience{ChannelID: *c.channel})
			if err != nil {
				t.Fatal(err)
			}
			if got := len(offers) == 1; got != c.on {
				t.Errorf("the store lists the offer = %v, want %v", got, c.on)
			}
		})
	}
}
