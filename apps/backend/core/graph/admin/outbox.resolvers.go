package admin

import (
	"context"

	"github.com/google/uuid"
	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// RetryDeadOutboxEvent is the resolver for the retryDeadOutboxEvent field.
func (r *mutationResolver) RetryDeadOutboxEvent(ctx context.Context, id string) (bool, error) {
	if err := auth.RequireGlobalPermission(ctx, r.AdminSvc, "scheduler.manage"); err != nil {
		return false, err
	}
	if r.Outbox == nil {
		return false, errNotConfigured("the event outbox")
	}
	eid, err := uuid.Parse(id)
	if err != nil {
		return false, errInvalidID("id", nil)
	}
	// Who did it is on the operation's audit row, as for every admin mutation: the operation's name, its variables, who sent it, whether it went through
	if _, err := r.Outbox.Requeue(ctx, eid); err != nil {
		return false, err
	}
	return true, nil
}

// DeadOutboxEvents is the resolver for the deadOutboxEvents field.
func (r *queryResolver) DeadOutboxEvents(ctx context.Context, limit *int32) ([]*model.DeadOutboxEvent, error) {
	if err := auth.RequireGlobalPermission(ctx, r.AdminSvc, "scheduler.manage"); err != nil {
		return nil, err
	}
	if r.Outbox == nil {
		return nil, errNotConfigured("the event outbox")
	}
	n := 0
	if limit != nil {
		n = int(*limit)
	}
	dead, err := r.Outbox.ListDead(ctx, n)
	if err != nil {
		return nil, err
	}
	out := make([]*model.DeadOutboxEvent, len(dead))
	for i, e := range dead {
		out[i] = deadEventToModel(e)
	}
	return out, nil
}
