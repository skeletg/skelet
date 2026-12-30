package plugin

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/sdk"
)

// cmd/plugingraph writes each plugin field's delegation, and Do - DoBatch for a field on a core type - is the one chokepoint giving plugin GraphQL the gating every other surface has - see sdk/graphql.go for the plugin-author contract

var ErrNoGraphResolver = errors.New("plugin: no graph resolver registered")

type graphKey struct {
	surface sdk.GraphSurface
	slug    string
}

var graphRegistry struct {
	mu    sync.RWMutex
	impls map[graphKey]any
}

func (h *Host) RegisterGraphResolver(slug string, surface sdk.GraphSurface, impl any) error {
	if impl == nil {
		return fmt.Errorf("plugin %s: RegisterGraphResolver(%s) called with nil impl", slug, surface) //apperr:unclassified registration at boot - the process refuses to start, no request sees it
	}
	if surface != sdk.GraphAdmin && surface != sdk.GraphFront {
		return fmt.Errorf("plugin %s: unknown graph surface %q", slug, surface) //apperr:unclassified registration at boot - the process refuses to start, no request sees it
	}
	key := graphKey{surface: surface, slug: slug}
	graphRegistry.mu.Lock()
	defer graphRegistry.mu.Unlock()
	if graphRegistry.impls == nil {
		graphRegistry.impls = make(map[graphKey]any)
	}
	if _, dup := graphRegistry.impls[key]; dup {
		return fmt.Errorf("plugin %s: duplicate %s graph resolver", slug, surface) //apperr:unclassified registration at boot - the process refuses to start, no request sees it
	}
	graphRegistry.impls[key] = impl
	return nil
}

// I is an interface the CALLER declares privately, so the plugin imports no core resolver contract and core imports no plugin package - Go matches them structurally call takes the ctx back rather than closing over the caller's, or the resolver runs outside Instrument's timeout, span and tagged logger while looking like it doesn't
func Do[I any, T any](ctx context.Context, surface sdk.GraphSurface, slug, field string, call func(context.Context, I) (T, error)) (T, error) {
	return do(ctx, surface, slug, field, call)
}

func do[I any, T any](ctx context.Context, surface sdk.GraphSurface, slug, field string, call func(context.Context, I) (T, error), opts ...InstrumentOption) (_ T, err error) {
	var zero T
	impl, ok := lookupGraphResolver(surface, slug)
	if !ok {
		return zero, fmt.Errorf("%w: %s.%s (%s)", ErrNoGraphResolver, slug, field, surface)
	}
	typed, ok := impl.(I)
	if !ok {
		return zero, apperr.Internalf("plugin %s: %s resolver does not implement %T (field %s)", slug, surface, *new(I), field)
	}
	ctx, finish, gate := Instrument(ctx, slug, "graph "+string(surface)+"."+field, graphChannelID(ctx), opts...)
	defer finish(&err)
	if gate != nil {
		return zero, gate
	}
	out, callErr := call(ctx, typed)
	return out, translateUserError(callErr)
}

// Plugins can't import apperr, so without this an unclassified resolver error reaches the storefront scrubbed to "internal error"
func translateUserError(err error) error {
	var ue *sdk.UserError
	if !errors.As(err, &ue) {
		return err
	}
	return apperr.New(ue.Code, userErrorClass(ue.Kind), ue.Message) //apperr:codes * a plugin names its own codes and says their kind - core cannot list them
}

func userErrorClass(k sdk.ErrorKind) apperr.Class {
	switch k {
	case sdk.ErrorNotFound:
		return apperr.ClassNotFound
	case sdk.ErrorConflict:
		return apperr.ClassConflict
	case sdk.ErrorForbidden:
		return apperr.ClassForbidden
	case sdk.ErrorUnavailable:
		return apperr.ClassUnavailable
	default:
		return apperr.ClassValidation
	}
}

// DoBatch serves a plugin's field on a core type for a whole list of parents in one call, the answers in the parents'
// order. The field is on every channel's schema and the plugin isn't on every channel, so where it's off each parent
// answers null rather than the core query failing. Unmetered, because it rides core's own listings: anonymous browsing
// must not spend the allowance the plugin's own work runs on, and a spent one must not fail those listings
func DoBatch[I any, E any](ctx context.Context, surface sdk.GraphSurface, slug, field string, parents int, call func(context.Context, I) ([]E, error)) ([]E, error) {
	out, err := do(ctx, surface, slug, field, call, Unmetered())
	if isGateError(err) {
		return make([]E, parents), nil
	}
	if err == nil && len(out) != parents {
		err = apperr.Internalf("plugin %s: %s answered %d values for %d parents", slug, field, len(out), parents)
	}
	if err != nil {
		return make([]E, parents), oncePerBatch(err, parents)
	}
	return out, nil
}

// gqlgen reports a batch resolver's plain error against every parent, so one plugin timeout on a page of 48 products
// is 48 errors in the response and 48 in the log. Against the first parent alone it's one, and the rest answer null
func oncePerBatch(err error, parents int) error {
	if parents == 0 {
		return err
	}
	errs := make(graphql.BatchErrorList, parents)
	errs[0] = err
	return errs
}

// Boot-time proof that a plugin still serves the fields its SDL declares, so drift fails the deploy
// rather than the first query to touch that field
func RequireGraphResolver[I any](surface sdk.GraphSurface, slug string) error {
	impl, ok := lookupGraphResolver(surface, slug)
	if !ok {
		return nil // not registered - either the plugin dir is gone, or it's out of plugins/firstparty while its SDL is still globbed into generated.go, and Do() answers ErrNoGraphResolver
	}
	if _, ok := impl.(I); !ok {
		//apperr:unclassified registration at boot - the process refuses to start, no request sees it
		return fmt.Errorf("plugin %s: %s graph resolver %T does not implement %T - its SDL and its Go methods have drifted",
			slug, surface, impl, *new(I))
	}
	return nil
}

func lookupGraphResolver(surface sdk.GraphSurface, slug string) (any, bool) {
	graphRegistry.mu.RLock()
	defer graphRegistry.mu.RUnlock()
	impl, ok := graphRegistry.impls[graphKey{surface: surface, slug: slug}]
	return impl, ok
}

// So a per-channel kill switch bites here the way it bites the payment hooks
func graphChannelID(ctx context.Context) uuid.UUID {
	if ch, ok := channel.FromContext(ctx); ok {
		return ch.ID
	}
	return uuid.Nil
}

func GraphResolverSlugs(surface sdk.GraphSurface) []string {
	graphRegistry.mu.RLock()
	defer graphRegistry.mu.RUnlock()
	out := make([]string, 0, len(graphRegistry.impls))
	for k := range graphRegistry.impls {
		if k.surface == surface {
			out = append(out, k.slug)
		}
	}
	sort.Strings(out)
	return out
}
