package blog

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/urlrewrite"
)

// urlrewrite.Service's tx form - its cache drops and events wait for the returned flush, run once the tx commits
type deferredRewriter interface {
	WithTxDeferred(t *sql.Tx) (*urlrewrite.Service, func(context.Context))
}

// A blog record and its storefront address are one save. fn gets the transaction and the rewriter bound to it (nil when the deployment has no rewrites), and what it returns rolls both back - so no post, category, tag or author is saved with no address, renamed with its address still at the old slug, or deleted with its address still answering.
// The rewrites' cache drops and events run only once the transaction has committed: an early drop lets a concurrent read cache the old answer again
func (s *core) saveWithAddress(ctx context.Context, fn func(t *sql.Tx, rw UrlRewriteSyncer) error) error {
	flush := func(context.Context) {}
	err := s.tx.InTransaction(ctx, func(t *sql.Tx) error {
		var rw UrlRewriteSyncer
		switch bound := s.urlRewrites.(type) {
		case nil:
		case deferredRewriter:
			rw, flush = bound.WithTxDeferred(t)
		default:
			rw = bound // a rewriter with no tx form writes outside this one; only its error can undo the save
		}
		return fn(t, rw)
	})
	if err != nil {
		return err
	}
	flush(ctx)
	return nil
}

// The path is named in what the admin reads - "request path already in use" alone doesn't say which
func writeAddress(ctx context.Context, rw UrlRewriteSyncer, entity string, id uuid.UUID, path string) error {
	if rw == nil {
		return nil
	}
	if err := rw.SyncCanonical(ctx, entity, id, path); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

// Canonical FIRST - until it moves, the record's own row still holds the old path and the redirect insert dies on the unique index, so the rename left no 301 at all
func moveAddress(ctx context.Context, rw UrlRewriteSyncer, entity string, id uuid.UUID, from, to string) error {
	if rw == nil {
		return nil
	}
	if err := rw.SyncCanonical(ctx, entity, id, to); err != nil {
		return fmt.Errorf("%s: %w", to, err)
	}
	if err := rw.CreateRedirect(ctx, from, entity, id, 301); err != nil {
		return fmt.Errorf("redirect from %s: %w", from, err)
	}
	return nil
}

func dropAddress(ctx context.Context, rw UrlRewriteSyncer, entity string, id uuid.UUID) error {
	if rw == nil {
		return nil
	}
	return rw.DeleteAllForEntity(ctx, entity, id)
}
