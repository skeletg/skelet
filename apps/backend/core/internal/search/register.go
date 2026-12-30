package search

import (
	"context"
	"errors"

	"github.com/opensearch-project/opensearch-go/v5/opensearchtransport"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func init() {
	// The backup tier refusing a read to protect the commerce pool. The code an unhealthy cluster answers with: to a caller both are search being down.
	// A sentinel carries no retry mark, which is right here - asking again at once is what the tier is shedding
	apperr.RegisterSentinel(ErrFallbackSaturated, "SEARCH_UNAVAILABLE", apperr.ClassUnavailable)
	apperr.RegisterClassifier(noNodeLeft)
}

// The client refuses a request without sending it once every node it knows is marked dead, so the round-tripper that names an outage (NewClientWithOptions) never sees
// that one. It is the same outage
func noNodeLeft(ctx context.Context, err error) (*apperr.Error, bool) {
	if apperr.Ended(ctx) || !errors.Is(err, opensearchtransport.ErrNoConnections) {
		return nil, false
	}
	return apperr.Outage(apperr.DepSearch, "", err), true
}
