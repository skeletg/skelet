package front

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"sync"

	"golang.org/x/sync/singleflight"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/graph/front/dataloaders"
	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/internal/currency"
	"github.com/skeletg/skelet/apps/backend/core/internal/review"
	"github.com/skeletg/skelet/apps/backend/core/internal/shipping"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

// Request-scoped batch of pre-fetched rows - list resolvers fill it once up front so per-product field resolvers and renderProduct read maps instead of one round-trip per row; every helper is nil-safe and falls through to a single-row fetch on a miss
type renderCache struct {
	mu sync.RWMutex

	flight singleflight.Group

	productTypes map[uuid.UUID]catalog.ProductType // by product_type_id, filled lazily by getProductType - a memoize cache, not a batch query, since catalog surfaces touch only a handful of types per request

	listings map[uuid.UUID][]catalog.ProductChannelListing // by product_id, from CatalogSvc.ListProductChannelListingsByProductIDs

	salable map[uuid.UUID]float64 // by product_id, always one channel per request (headers resolve exactly one) - value is the salable count, sentinel -1 = always in stock

	backorderable map[uuid.UUID]bool // by product_id; presence means primed, and since the bool zero value is a real answer callers MUST use comma-ok

	aggregates map[uuid.UUID]review.Aggregates // by product_id, missing = no approved reviews so callers fall back to the empty Aggregates

	assignedQuestions map[questionCacheKey][]review.Question // by (product_type_id, locale), reused across products of the same type within a request

	voteCounts map[uuid.UUID]review.VoteCounts // by review id, primed in one batch by Product.reviews so helpfulCount / notHelpfulCount don't each round-trip; missing = no votes yet

	votesPrimed map[uuid.UUID]struct{} // lets MyVote tell "no row for this review (didn't vote)" from "never primed" - a separate set rather than a map sentinel keeps the counts clean for signed-in and anon callers alike

	myVotes map[uuid.UUID]int16 // by review id, value is the caller's own -1 or +1; missing = hasn't voted

	currencies map[string]currency.Currency // by uppercase ISO 4217 code

	// One read for the whole request - the browse path needs attributes twice (facet dressing + channel filter-slug translation) and every rendered product derives localized names off them
	attributes       []catalog.Attribute
	attributesLoaded bool // distinguishes "no attributes" from "not fetched yet"

	attrNameMaps map[string]attrNameMaps // locale-resolved display names built once per (request, locale) from the full attribute content tables - spares the localizer a content query per product

	localeValues       map[uuid.UUID][]catalog.ProductAttributeLocaleValue // by product_id, plain_text translations across ALL locales - callers filter
	localeValuesPrimed map[uuid.UUID]struct{}                              // marks ids the batch loader has seen so "no translations" doesn't re-query per product

	configSources   map[string][]config.Option
	groupsPrimed    map[string]bool
	attributeValues map[string][]*model.ProductAttributeValue
	childVisibility map[uuid.UUID]childVisibility

	rawBundleOptions map[string][]catalog.BundleOption // unfiltered - copy before filtering
	bundleOptions    map[string][]catalog.BundleOption
	groupedMembers   map[string][]catalog.GroupedMember

	promoAttrKVs map[uuid.UUID]map[string]string // by product_id, attribute KVs captured BEFORE the isPublic filter so promotion display rules keep matching private attributes

	shippingQuotes map[string]shipping.QuoteResult // by the whole rate request - a checkout request quotes the same cart at the same destination several times
}

type attrNameMaps struct { // keyed by stringified attribute / value UUIDs, the shape the model walkers consume directly
	attrNames  map[string]string
	valueNames map[string]string
}

type questionCacheKey struct {
	productTypeID uuid.UUID
	locale        string
}

type renderCacheCtxKey struct{}

func withRenderCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, renderCacheCtxKey{}, newRenderCache())
}

// Without this middleware the primeX / cachedX helpers fall through to single-row fetches - safe, but the whole optimisation is gone
func RenderCacheMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withRenderCache(r.Context())))
	})
}

// A failed fetch stores nothing, so the next caller retries
func renderMemo[T any](c *renderCache, key string, hit func() (T, bool), fetch func() (T, error), store func(T)) (T, error) {
	if c == nil {
		return fetch()
	}
	if v, ok := hit(); ok {
		return v, nil
	}
	v, err, _ := c.flight.Do(key, func() (any, error) {
		if v, ok := hit(); ok {
			return v, nil
		}
		v, err := fetch()
		if err != nil {
			return v, err
		}
		store(v)
		return v, nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return v.(T), nil
}

// Primes id's whole group on the first miss - a product outside any group primes alone, so its concurrent field resolvers share one fetch
func (r *Resolver) primeGroupOnce(ctx context.Context, what string, id uuid.UUID, prime func([]uuid.UUID) error) bool {
	c := getRenderCache(ctx)
	if c == nil {
		return false
	}
	members := dataloaders.For(ctx).GroupMembers(id)
	if len(members) == 0 {
		members = []uuid.UUID{id}
	}
	key := what + ":" + members[0].String()
	_, err := renderMemo(c, "group:"+key,
		func() (bool, bool) {
			c.mu.RLock()
			defer c.mu.RUnlock()
			return true, c.groupsPrimed[key]
		},
		func() (bool, error) { return true, prime(members) },
		func(bool) {
			c.mu.Lock()
			c.groupsPrimed[key] = true
			c.mu.Unlock()
		})
	return err == nil
}

// The request's quotes for req, fetched once - req carries the destination, the lines and the discounted subtotal, so an identical request is an identical quote. A failed fetch isn't stored
func cachedShippingQuotes(ctx context.Context, req shipping.RateRequest, fetch func() (shipping.QuoteResult, error)) (shipping.QuoteResult, error) {
	c := getRenderCache(ctx)
	if c == nil {
		return fetch()
	}
	b, err := json.Marshal(req)
	if err != nil {
		return fetch()
	}
	key := string(b)
	return renderMemo(c, "shipq:"+key,
		func() (shipping.QuoteResult, bool) {
			c.mu.RLock()
			defer c.mu.RUnlock()
			v, ok := c.shippingQuotes[key]
			return v, ok
		},
		fetch,
		func(v shipping.QuoteResult) {
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.shippingQuotes == nil {
				c.shippingQuotes = map[string]shipping.QuoteResult{}
			}
			c.shippingQuotes[key] = v
		})
}

func getRenderCache(ctx context.Context) *renderCache { // nil when no middleware ran - callers must nil-check
	c, _ := ctx.Value(renderCacheCtxKey{}).(*renderCache)
	return c
}

func newRenderCache() *renderCache {
	return &renderCache{
		productTypes:       map[uuid.UUID]catalog.ProductType{},
		listings:           map[uuid.UUID][]catalog.ProductChannelListing{},
		salable:            map[uuid.UUID]float64{},
		backorderable:      map[uuid.UUID]bool{},
		aggregates:         map[uuid.UUID]review.Aggregates{},
		assignedQuestions:  map[questionCacheKey][]review.Question{},
		voteCounts:         map[uuid.UUID]review.VoteCounts{},
		votesPrimed:        map[uuid.UUID]struct{}{},
		myVotes:            map[uuid.UUID]int16{},
		currencies:         map[string]currency.Currency{},
		attrNameMaps:       map[string]attrNameMaps{},
		localeValues:       map[uuid.UUID][]catalog.ProductAttributeLocaleValue{},
		localeValuesPrimed: map[uuid.UUID]struct{}{},
		promoAttrKVs:       map[uuid.UUID]map[string]string{},
		configSources:      map[string][]config.Option{},
		groupsPrimed:       map[string]bool{},
		attributeValues:    map[string][]*model.ProductAttributeValue{},
		childVisibility:    map[uuid.UUID]childVisibility{},
		rawBundleOptions:   map[string][]catalog.BundleOption{},
		bundleOptions:      map[string][]catalog.BundleOption{},
		groupedMembers:     map[string][]catalog.GroupedMember{},
	}
}

func (r *Resolver) stashPromotionAttrKVs(ctx context.Context, productID uuid.UUID, values []*model.ProductAttributeValue) {
	c := getRenderCache(ctx)
	if c == nil {
		return
	}
	kvs := attributeKVsFromModelValues(values)
	c.mu.Lock()
	c.promoAttrKVs[productID] = kvs
	c.mu.Unlock()
}

func (r *Resolver) cachedPromotionAttrKVs(ctx context.Context, productID uuid.UUID) (map[string]string, bool) {
	c := getRenderCache(ctx)
	if c == nil {
		return nil, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	kvs, ok := c.promoAttrKVs[productID]
	return kvs, ok
}

func (r *Resolver) getAttributesCached(ctx context.Context) ([]catalog.Attribute, error) { // attribute metadata is small and read-only within a request, and browse + render both consult it repeatedly
	c := getRenderCache(ctx)
	return renderMemo(c, "attrs",
		func() ([]catalog.Attribute, bool) {
			c.mu.RLock()
			defer c.mu.RUnlock()
			return c.attributes, c.attributesLoaded
		},
		func() ([]catalog.Attribute, error) {
			if r.AttributeCache != nil {
				return r.AttributeCache.List(ctx)
			}
			return r.CatalogSvc.ListAttributes(ctx)
		},
		func(attrs []catalog.Attribute) {
			c.mu.Lock()
			c.attributes = attrs
			c.attributesLoaded = true
			c.mu.Unlock()
		})
}

// One query per request for the whole product list, plus one per configurable parent for its children, instead of one per rendered product
func (r *Resolver) primeProductAttributeLocaleValues(ctx context.Context, productIDs []uuid.UUID) {
	c := getRenderCache(ctx)
	if c == nil || len(productIDs) == 0 {
		return
	}
	c.mu.RLock()
	missing := make([]uuid.UUID, 0, len(productIDs))
	for _, id := range productIDs {
		if _, ok := c.localeValuesPrimed[id]; !ok {
			missing = append(missing, id)
		}
	}
	c.mu.RUnlock()
	if len(missing) == 0 {
		return
	}
	rows, err := r.CatalogSvc.ListProductAttributeLocaleValuesByProductIDs(ctx, missing)
	if err != nil {
		return // localization is dressing - a failed batch degrades to canonical values rather than failing the render
	}
	c.mu.Lock()
	for _, row := range rows {
		c.localeValues[row.ProductID] = append(c.localeValues[row.ProductID], row)
	}
	for _, id := range missing {
		c.localeValuesPrimed[id] = struct{}{}
	}
	c.mu.Unlock()
}

func (r *Resolver) cachedProductLocaleValues(ctx context.Context, productID uuid.UUID) []catalog.ProductAttributeLocaleValue { // all locales, callers filter - only meaningful after primeProductAttributeLocaleValues
	c := getRenderCache(ctx)
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.localeValues[productID]
}

// Hands back the type WITH assigned attributes hydrated - buildProductAttributeValues projects attributeValues by iterating pt.Attributes, so a bare row silently empties them for the product and every child
// The ONLY product-type getter - a bare or DataLoader variant would hand back attribute-less rows, so there deliberately isn't one
func (r *Resolver) getProductType(ctx context.Context, id uuid.UUID) (catalog.ProductType, error) {
	c := getRenderCache(ctx)
	return renderMemo(c, "pt:"+id.String(),
		func() (catalog.ProductType, bool) {
			c.mu.RLock()
			defer c.mu.RUnlock()
			pt, ok := c.productTypes[id]
			return pt, ok
		},
		func() (catalog.ProductType, error) {
			return r.Metadata.productType(ctx, id, func(ctx context.Context) (catalog.ProductType, error) { return r.CatalogSvc.GetProductType(ctx, id) })
		},
		func(pt catalog.ProductType) {
			c.mu.Lock()
			c.productTypes[id] = pt
			c.mu.Unlock()
		})
}

// primeListingsAndChannels is the hot-path source on list resolvers, and the DataLoader behind it covers per-field-resolver call sites where no primer ran
func (r *Resolver) getProductChannelListings(ctx context.Context, productID uuid.UUID) ([]catalog.ProductChannelListing, error) {
	c := getRenderCache(ctx)
	if c != nil {
		c.mu.RLock()
		rows, ok := c.listings[productID]
		c.mu.RUnlock()
		if ok {
			return rows, nil
		}
	}
	if loaders := dataloaders.For(ctx); loaders != nil {
		return loaders.LoadProductListings(ctx, productID)
	}
	rows, err := r.CatalogSvc.ListProductChannelListings(ctx, productID)
	if err != nil {
		return nil, err
	}
	if c != nil {
		c.mu.Lock()
		c.listings[productID] = rows
		c.mu.Unlock()
	}
	return rows, nil
}

func (r *Resolver) primeListings(ctx context.Context, productIDs []uuid.UUID) error {
	c := getRenderCache(ctx)
	if c == nil || len(productIDs) == 0 {
		return nil
	}
	byProduct, err := dataloaders.StorefrontListings(ctx, r.CatalogSvc, productIDs)
	if err != nil {
		return err
	}
	c.mu.Lock()
	maps.Copy(c.listings, byProduct)
	for _, pid := range productIDs { // every requested product needs an entry or a missing-key read falls through to a redundant single-row fetch
		if _, ok := c.listings[pid]; !ok {
			c.listings[pid] = nil
		}
	}
	c.mu.Unlock()
	return nil
}

func (r *Resolver) primeStock(ctx context.Context, productIDs []uuid.UUID, channelID uuid.UUID) error { // one inventory read so later InStock / SalableQuantity / Backorderable resolvers just read the maps - no channel primes backorderable alone
	c := getRenderCache(ctx)
	if c == nil || len(productIDs) == 0 || r.InventorySvc == nil {
		return nil
	}
	if channelID == uuid.Nil {
		return r.primeBackorderable(ctx, productIDs)
	}
	salable, backorderable, err := r.InventorySvc.StockByProductIDs(ctx, productIDs, channelID)
	if err != nil {
		return err
	}
	c.mu.Lock()
	maps.Copy(c.salable, salable)
	for _, pid := range productIDs {
		c.backorderable[pid] = backorderable[pid]
	}
	c.mu.Unlock()
	return nil
}

func (r *Resolver) cachedSalable(ctx context.Context, productID uuid.UUID) (float64, bool) { // false means primeSalable never covered this pair - the field resolver falls back to a single-product Salable call
	c := getRenderCache(ctx)
	if c == nil {
		return 0, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	v, ok := c.salable[productID]
	return v, ok
}

// One query so Product.backorderable and the InStock zero-stock fallback don't each fire an inventory lookup per card - products with no tracked inventory item map to false
func (r *Resolver) primeBackorderable(ctx context.Context, productIDs []uuid.UUID) error {
	c := getRenderCache(ctx)
	if c == nil || len(productIDs) == 0 || r.InventorySvc == nil {
		return nil
	}
	byID, err := r.InventorySvc.BackorderableByProductIDs(ctx, productIDs)
	if err != nil {
		return err
	}
	c.mu.Lock()
	for _, pid := range productIDs {
		c.backorderable[pid] = byID[pid] // missing key = false (untracked)
	}
	c.mu.Unlock()
	return nil
}

func (r *Resolver) cachedBackorderable(ctx context.Context, productID uuid.UUID) (bool, bool) { // (false, false) means primeBackorderable never ran, so the field resolver falls back to a single-item lookup
	c := getRenderCache(ctx)
	if c == nil {
		return false, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	v, ok := c.backorderable[productID]
	return v, ok
}

// Batches every per-card association so the Product field resolvers on a rendered list read the cache instead of one query per card - best-effort, a failed batch degrades to per-card fetches rather than failing the render
func (r *Resolver) primeProductCards(ctx context.Context, productIDs []uuid.UUID, channelID uuid.UUID) {
	if len(productIDs) == 0 {
		return
	}
	dataloaders.For(ctx).RegisterGroup(productIDs)
	const eachForItself = "product cards not primed, each one reads for itself"
	applog.Survived(ctx, r.primeListings(ctx, productIDs), eachForItself, "what", "listings")
	applog.Survived(ctx, r.primeReviewAggregates(ctx, productIDs), eachForItself, "what", "review aggregates")
	r.primeProductAttributeLocaleValues(ctx, productIDs)
	applog.Survived(ctx, r.primeStock(ctx, productIDs, channelID), eachForItself, "what", "stock")
}

func (r *Resolver) primeReviewAggregates(ctx context.Context, productIDs []uuid.UUID) error {
	c := getRenderCache(ctx)
	if c == nil || len(productIDs) == 0 || r.ReviewSvc == nil {
		return nil
	}
	byID, err := r.ReviewSvc.GetOverallAggregatesByProductIDs(ctx, productIDs)
	if err != nil {
		return err
	}
	c.mu.Lock()
	maps.Copy(c.aggregates, byID)
	for _, pid := range productIDs { // mark the review-less products too, or every miss re-queries
		if _, ok := c.aggregates[pid]; !ok {
			c.aggregates[pid] = review.Aggregates{Distribution: [5]int{}}
		}
	}
	c.mu.Unlock()
	return nil
}

// Two round-trips total (counts, then my-votes) for the whole page - without it Review.helpfulCount / notHelpfulCount / myVote each fire their own SQL per review, an N+1 on the PDP reviews list
// Safe to call repeatedly: ids already in votesPrimed are skipped, so a re-render after a vote mutation doesn't redo the batch
func (r *Resolver) primeReviewVotes(ctx context.Context, reviewIDs []uuid.UUID) error {
	c := getRenderCache(ctx)
	if c == nil || len(reviewIDs) == 0 || r.ReviewSvc == nil {
		return nil
	}
	c.mu.RLock()
	pending := make([]uuid.UUID, 0, len(reviewIDs)) // only the ids not yet primed
	for _, id := range reviewIDs {
		if _, ok := c.votesPrimed[id]; !ok {
			pending = append(pending, id)
		}
	}
	c.mu.RUnlock()
	if len(pending) == 0 {
		return nil
	}
	counts, err := r.ReviewSvc.GetVoteCountsByReviewIDs(ctx, pending)
	if err != nil {
		return err
	}
	voter, voterErr := r.voterFromContext(ctx) // my-votes is caller-keyed, so it rides the primer instead of a cached-by-reviewID field to keep the one-round-trip win - empty map when the caller has no usable voter identity
	var mine map[uuid.UUID]int16
	if voterErr == nil {
		mine, err = r.ReviewSvc.GetMyVotesByReviewIDs(ctx, voter, pending)
		if err != nil {
			return err
		}
	}
	c.mu.Lock()
	for _, id := range pending {
		c.votesPrimed[id] = struct{}{}
		if vc, ok := counts[id]; ok {
			c.voteCounts[id] = vc
		}
		if v, ok := mine[id]; ok {
			c.myVotes[id] = v
		}
	}
	c.mu.Unlock()
	return nil
}

// Resolution order is render-cache primed map (filled by primeReviewVotes on the paths that prime it), then the DataLoader that auto-batches across the resolver tree, then a single-row service call
func (r *Resolver) cachedVoteCounts(ctx context.Context, reviewID uuid.UUID) (review.VoteCounts, error) {
	c := getRenderCache(ctx)
	if c != nil {
		c.mu.RLock()
		_, primed := c.votesPrimed[reviewID]
		v := c.voteCounts[reviewID]
		c.mu.RUnlock()
		if primed {
			return v, nil
		}
	}
	if loaders := dataloaders.For(ctx); loaders != nil {
		return loaders.ReviewVoteCounts.Load(ctx, reviewID)()
	}
	counts, err := r.ReviewSvc.GetVoteCountsByReviewIDs(ctx, []uuid.UUID{reviewID})
	if err != nil {
		return review.VoteCounts{}, err
	}
	return counts[reviewID], nil
}

// Same resolution order as cachedVoteCounts - the loader's batch fn resolves the voter from context itself, which keeps this helper signature-compatible
func (r *Resolver) cachedMyVote(ctx context.Context, reviewID uuid.UUID) (int16, error) {
	c := getRenderCache(ctx)
	if c != nil {
		c.mu.RLock()
		_, primed := c.votesPrimed[reviewID]
		v := c.myVotes[reviewID]
		c.mu.RUnlock()
		if primed {
			return v, nil
		}
	}
	if loaders := dataloaders.For(ctx); loaders != nil {
		return loaders.MyReviewVote.Load(ctx, reviewID)()
	}
	voter, err := r.voterFromContext(ctx)
	if err != nil {
		return 0, nil
	}
	mine, err := r.ReviewSvc.GetMyVotesByReviewIDs(ctx, voter, []uuid.UUID{reviewID})
	if err != nil {
		return 0, err
	}
	return mine[reviewID], nil
}

func (r *Resolver) cachedAggregates(ctx context.Context, productID uuid.UUID) (review.Aggregates, error) { // same render-cache then loader then service chain as cachedVoteCounts
	c := getRenderCache(ctx)
	if c != nil {
		c.mu.RLock()
		agg, ok := c.aggregates[productID]
		c.mu.RUnlock()
		if ok {
			return agg, nil
		}
	}
	if loaders := dataloaders.For(ctx); loaders != nil {
		return loaders.ReviewOverall.Load(ctx, productID)()
	}
	return r.ReviewSvc.GetAggregates(ctx, productID)
}

func (r *Resolver) perQuestionAggregates(ctx context.Context, productID uuid.UUID) ([]review.QuestionAverage, error) {
	if loaders := dataloaders.For(ctx); loaders != nil {
		agg, err := loaders.ReviewAggregates.Load(ctx, productID)()
		return agg.PerQuestion, err
	}
	agg, err := r.ReviewSvc.GetAggregates(ctx, productID)
	return agg.PerQuestion, err
}

func (r *Resolver) getAssignedQuestionsLocalized(ctx context.Context, productTypeID uuid.UUID, locale string) ([]review.Question, error) { // memoized per (product type, locale) so a PLP of 24 same-type cards costs exactly one round-trip
	key := questionCacheKey{productTypeID: productTypeID, locale: locale}
	c := getRenderCache(ctx)
	return renderMemo(c, "aq:"+productTypeID.String()+":"+locale,
		func() ([]review.Question, bool) {
			c.mu.RLock()
			defer c.mu.RUnlock()
			qs, ok := c.assignedQuestions[key]
			return qs, ok
		},
		func() ([]review.Question, error) {
			return r.ReviewSvc.ListAssignedQuestionsLocalized(ctx, productTypeID, locale)
		},
		func(qs []review.Question) {
			c.mu.Lock()
			c.assignedQuestions[key] = qs
			c.mu.Unlock()
		})
}

func (r *Resolver) getCurrency(ctx context.Context, code string) (currency.Currency, error) { // memoized so N channels asking for `currency` cost at most one round-trip per unique code
	c := getRenderCache(ctx)
	if c != nil {
		c.mu.RLock()
		cur, ok := c.currencies[code]
		c.mu.RUnlock()
		if ok {
			return cur, nil
		}
	}
	cur, err := r.CurrencySvc.GetByCode(ctx, code)
	if err != nil {
		return currency.Currency{}, err
	}
	if c != nil {
		c.mu.Lock()
		c.currencies[code] = cur
		c.mu.Unlock()
	}
	return cur, nil
}
