package wiring

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.uber.org/fx"

	"github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/audienceio"
	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/internal/catalogio"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/customer"
	"github.com/skeletg/skelet/apps/backend/core/internal/customerio"
	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	"github.com/skeletg/skelet/apps/backend/core/internal/datajob"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/integration"
	"github.com/skeletg/skelet/apps/backend/core/internal/inventory"
	"github.com/skeletg/skelet/apps/backend/core/internal/orderio"
	pluginhost "github.com/skeletg/skelet/apps/backend/core/internal/plugin"
	"github.com/skeletg/skelet/apps/backend/core/internal/promotion"
	"github.com/skeletg/skelet/apps/backend/core/internal/signalsclient"
	"github.com/skeletg/skelet/apps/backend/core/internal/tax"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	signalsv1 "github.com/skeletg/skelet/apps/backend/core/signalsapi/v1"
)

// One registry and one runner behind the whole import/export surface - GraphQL, the HTTP upload/download routes and the CLI all read the same registrations
var DataTransfer = fx.Module("datatransfer",
	fx.Provide(newDataRegistry, newDataJobService),
)

type dataResourceDeps struct {
	fx.In

	Queries   *db.Queries
	Catalog   *catalog.Service
	Channel   *channel.Service
	Customer  *customer.Service
	Inventory *inventory.Service
	Tax       *tax.Service
	Promotion *promotion.Service
	Signals   *signalsclient.Client
	Admin     *admin.Service
}

// The suite answers who is in a segment - core never holds the membership
// An export runs detached, so it acts as the admin who queued it rather than as core itself
func (d dataResourceDeps) segmentMembers(ctx context.Context, actorID, segmentID uuid.UUID) ([]uuid.UUID, error) {
	authed, err := d.Signals.AsAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	var out []uuid.UUID
	for token := ""; ; {
		res, err := d.Signals.Segments.ListMembers(authed, &signalsv1.ListMembersRequest{
			SegmentId: segmentID.String(), PageSize: 1000, PageToken: token,
		})
		if err != nil {
			return nil, err
		}
		for _, m := range res.GetMembers() {
			if id, perr := uuid.Parse(m.GetCustomerId()); perr == nil {
				out = append(out, id)
			}
		}
		if token = res.GetNextPageToken(); token == "" {
			return out, nil
		}
	}
}

func (d dataResourceDeps) customerEmails(ctx context.Context, ids []uuid.UUID) ([]string, error) {
	return d.Queries.CustomerEmailsByIDs(ctx, ids)
}

func newDataRegistry(d dataResourceDeps) *dataio.Registry { // registered here rather than from each package's init() because every handler closes over a live service, the same reason internal/adminaction registers late
	reg := dataio.NewRegistry()
	reg.Register(catalogio.Resource(d.Queries, d.Catalog))
	reg.Register(catalogio.CategoryResource(d.Catalog))
	reg.Register(customerio.CustomerResource(d.Queries, d.Customer))
	reg.Register(orderio.OrderLineResource(d.Queries))
	skus := catalogSKULookup{cat: d.Catalog, admins: d.Admin}
	reg.Register(inventory.LevelResource(d.Queries, d.Inventory, skus, skus))
	reg.Register(tax.RateResource(d.Tax))
	reg.Register(promotion.CodeResource(d.Promotion))
	// Membership is the suite's and addresses are core's, so the export asks each for its own half
	reg.Register(audienceio.Resource(d.segmentMembers, d.customerEmails))
	for _, res := range pluginhost.DataResources() {
		reg.Register(res)
	}

	// Mirrors config.RegisterSource - what keeps entity pickers out of the dashboard entirely
	reg.RegisterSource(promotion.SourceRules, func(ctx context.Context) ([]dataio.Choice, error) {
		rules, _, err := d.Promotion.ListRules(ctx, promotion.RuleFilter{AllChannels: true}, choiceLimit, 0)
		if err != nil {
			return nil, err
		}
		return ruleChoices(ctx, d.Admin, rules)
	})
	reg.RegisterSource(inventory.SourceAdjustmentReasons, func(ctx context.Context) ([]dataio.Choice, error) {
		reasons, err := d.Inventory.ListAdjustmentReasons(ctx, false)
		if err != nil {
			return nil, err
		}
		out := make([]dataio.Choice, len(reasons))
		for i, reason := range reasons {
			out[i] = dataio.Choice{Value: reason.Code, Label: reason.Name}
		}
		return out, nil
	})
	reg.RegisterSource(audienceio.SourceSegments, func(ctx context.Context) ([]dataio.Choice, error) {
		authed, err := d.Signals.Authed(ctx) // the picker renders for the admin on the data page
		if err != nil {
			return nil, err
		}
		res, err := d.Signals.Segments.ListSegments(authed, &signalsv1.ListSegmentsRequest{PageSize: choiceLimit})
		if err != nil {
			return nil, err
		}
		segments := res.GetSegments()
		out := make([]dataio.Choice, len(segments))
		for i, s := range segments {
			out[i] = dataio.Choice{Value: s.GetId(), Label: s.GetName()}
		}
		return out, nil
	})

	if err := reg.ValidateSources(); err != nil { // after registration, so a typo fails the boot rather than rendering an empty dropdown
		panic(fmt.Sprintf("dataio: %v", err))
	}
	return reg
}

// A picker, not a report - past this many an admin wants search, which is its own feature
const choiceLimit = 200

// Keeps internal/inventory off internal/catalog and off the admin service: the stock resource needs a SKU turned into an
// id, and to be told whether whoever is importing may change that product
type catalogSKULookup struct {
	cat    *catalog.Service
	admins *admin.Service
}

func (l catalogSKULookup) ProductIDBySKU(ctx context.Context, sku string) (uuid.UUID, error) {
	p, err := l.cat.GetProductBySKU(ctx, sku)
	if err != nil {
		return uuid.Nil, err
	}
	return p.ID, nil
}

// The rule the inventory mutations apply, on the actor the import runs as: inventory.manage on every channel that lists the
// product. Whoever holds it everywhere is answered without the listings being read, which is most stock files
func (l catalogSKULookup) MayChange(ctx context.Context, productID uuid.UUID) error {
	const slug = "inventory.manage"
	if auth.RequireGlobalPermission(ctx, l.admins, slug) == nil {
		return nil
	}
	listings, err := l.cat.ListProductChannelListings(ctx, productID)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, len(listings))
	for i, li := range listings {
		ids[i] = li.ChannelID
	}
	err = auth.RequireOnListedChannels(ctx, l.admins, slug, ids)
	if errors.Is(err, auth.ErrForbidden) || errors.Is(err, auth.ErrUnauthenticated) {
		return inventory.ErrStockOutOfScope
	}
	return err
}

// A nil Storage is survivable: the hub still lists resources and history, and queueing a run says why it can't
func newDataJobService(q *db.Queries, reg *dataio.Registry, private PrivateStorage, cfg *config.Service, admins *admin.Service, integrations *integration.Service) *datajob.Service {
	var blobs datajob.Blobs
	if private.Storage != nil {
		blobs = private.Storage
	} else {
		slog.Warn("object storage is not configured - import and export jobs will refuse to run")
	}
	svc := datajob.New(q, reg, blobs)
	svc.SetConfig(cfg)
	svc.SetActors(jobActors{admins: admins, integrations: integrations, now: time.Now})
	return svc
}

// Who queued an import, looked up when it runs - an admin as their row and roles stand now, a token as its row and
// permissions do. Neither is read off anything the job carries but the id
type jobActors struct {
	admins       *admin.Service
	integrations *integration.Service
	now          func() time.Time
}

// The context the admin API would have built for this caller had they made a request just now, less the session: an admin
// with their current superuser flag, or a token with its current permissions and channel pin. The request cache holds the
// admin's grants for the length of the job, as it does for the length of a request
func (a jobActors) As(ctx context.Context, adminID, integrationID uuid.UUID) (context.Context, error) {
	ctx = auth.WithRequestCache(ctx)
	switch {
	case adminID != uuid.Nil:
		u, err := a.admins.GetByID(ctx, adminID)
		if errors.Is(err, admin.ErrAdminNotFound) || (err == nil && !u.IsActive) {
			return nil, datajob.ErrActorInactive
		}
		if err != nil {
			return nil, err
		}
		return auth.WithAdmin(ctx, &auth.Claims{AdminID: u.ID, Email: u.Email, IsSuperuser: u.IsSuperuser}), nil
	case integrationID != uuid.Nil:
		i, err := a.integrations.Get(ctx, integrationID)
		if errors.Is(err, integration.ErrNotFound) || (err == nil && (!i.IsActive || (i.ExpiresAt.Valid && a.now().After(i.ExpiresAt.Time)))) {
			return nil, datajob.ErrActorInactive
		}
		if err != nil {
			return nil, err
		}
		perms := make(map[string]struct{}, len(i.Permissions))
		for _, p := range i.Permissions {
			perms[p.Slug] = struct{}{}
		}
		return auth.WithApiToken(ctx, &auth.ApiTokenClaims{TokenID: i.ID, Name: i.Name, Permissions: perms, ChannelID: i.ChannelID}), nil
	}
	// Deleting an admin or a token clears it from its jobs, so a job with neither was queued by someone who is gone
	return nil, datajob.ErrActorInactive
}

// The rule the upload route applies, on the same checker
func (a jobActors) MayImport(ctx context.Context, res dataio.Resource, channelID uuid.UUID) error {
	err := auth.RequireScopedOrGlobal(ctx, a.admins, res.ImportPermission, channelID, res.GlobalFor(dataio.DirectionImport))
	if errors.Is(err, auth.ErrForbidden) || errors.Is(err, auth.ErrUnauthenticated) {
		return datajob.ErrNotPermitted
	}
	return err
}

func ruleChoices(ctx context.Context, svc auth.ChannelScopeProvider, rules []promotion.Rule) ([]dataio.Choice, error) {
	permitted, err := auth.LoadPermittedChannels(ctx, svc, "promotions.manage")
	if err != nil {
		return nil, err
	}
	out := make([]dataio.Choice, 0, len(rules))
	for _, r := range rules {
		if permitted.AllowsOptional(r.ChannelID) {
			out = append(out, dataio.Choice{Value: r.ID.String(), Label: r.Name})
		}
	}
	return out, nil
}
