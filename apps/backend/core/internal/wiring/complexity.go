package wiring

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler/extension"

	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

const (
	// The floor as well as the default: the bundled storefronts' product query sits just under it, so a lower cap is a storefront that can't render a product
	frontComplexityFloor = 300
	// Every storefront request passes this gate, so the setting is read at most this often - a change takes effect within it, with no deploy
	frontComplexityMemoTTL = 15 * time.Second
)

type complexityMemo struct {
	limit   int
	expires time.Time
}

// The storefront surface's query-complexity cap, read from general/security/storefront_query_complexity. A project whose storefront asks for more than the bundled ones raises it there instead of patching core; nothing can lower it past the floor, and an unreadable setting falls back to the floor rather than opening the gate
func frontComplexityLimit(cfg *config.Service) *extension.ComplexityLimit {
	return complexityLimitFrom(func(ctx context.Context) (int64, error) {
		return cfg.GetInt(ctx, config.FrontQueryComplexityPath, config.DefaultScope)
	}, time.Now)
}

func complexityLimitFrom(read func(context.Context) (int64, error), now func() time.Time) *extension.ComplexityLimit {
	var memo atomic.Pointer[complexityMemo]
	return &extension.ComplexityLimit{Func: func(ctx context.Context, _ *graphql.OperationContext) int {
		if m := memo.Load(); m != nil && now().Before(m.expires) {
			return m.limit
		}
		limit := frontComplexityFloor
		if n, err := read(ctx); err == nil && n > frontComplexityFloor {
			limit = int(min(n, 1<<20))
		}
		memo.Store(&complexityMemo{limit: limit, expires: now().Add(frontComplexityMemoTTL)})
		return limit
	}}
}
