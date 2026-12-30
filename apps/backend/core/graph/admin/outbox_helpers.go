package admin

// Lives here rather than outbox.resolvers.go - gqlgen moves helper functions out of a resolver file when it regenerates it

import (
	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/outbox"
)

func deadEventToModel(e outbox.DeadEvent) *model.DeadOutboxEvent {
	m := &model.DeadOutboxEvent{
		ID:        e.ID.String(),
		EventType: e.EventType,
		CreatedAt: e.CreatedAt,
		DiedAt:    e.DiedAt,
		Attempts:  int32(e.Attempts),
		LastError: e.LastError,
	}
	if e.RequestID != "" {
		m.RequestID = &e.RequestID
	}
	return m
}
