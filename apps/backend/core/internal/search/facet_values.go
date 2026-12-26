package search

import (
	"context"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
)

const (
	facetValuesDefaultLimit = 50
	// One page, on either tier - the Postgres query's own ceiling
	facetValuesMaxLimit = catalog.FacetCountMaxValues
	// A terms aggregation has no offset: page N is the first offset+limit buckets with the head cut off, so the window is bounded or a deep page costs the whole list
	facetValuesMaxWindow = 5000
	// Bounds the regexp the search becomes - five characters a letter at most, against index.max_regex_length's 1000
	facetValuesSearchMaxRunes = 64
)

// FacetValuesRequest asks for the values of ONE facet under a listing's filters - the page past what the listing itself carried, or the values matching what the shopper typed into the filter's search box
type FacetValuesRequest struct {
	ChannelID uuid.UUID
	Locale    string
	// The listing's own text query, as BrowseProducts took it
	Query  string
	Filter BrowseFilter
	// The attribute whose values are wanted
	Slug string
	// Narrows the VALUES by name, case-insensitively. The products they are counted over don't change
	Search        string
	Limit, Offset int
}

type FacetValuesResult struct {
	Buckets []FacetBucket
	HasMore bool
}

func clampFacetValuesPage(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = facetValuesDefaultLimit
	} else if limit > facetValuesMaxLimit {
		limit = facetValuesMaxLimit
	}
	if offset < 0 {
		offset = 0
	}
	if offset+limit > facetValuesMaxWindow {
		offset = facetValuesMaxWindow - limit
	}
	return limit, offset
}

func clampFacetValuesSearch(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > facetValuesSearchMaxRunes {
		s = string(r[:facetValuesSearchMaxRunes])
	}
	return s
}

// Counted exactly as BrowseProducts counts that facet - every active filter but its own, within the same text query - so a value found here carries the count the sidebar would have shown had the cap not cut it
func (i *ProductIndexer) FacetValues(ctx context.Context, r FacetValuesRequest) (FacetValuesResult, error) {
	limit, offset := clampFacetValuesPage(r.Limit, r.Offset)
	sc := i.browseScope(ctx, r.ChannelID, r.Locale, strings.TrimSpace(r.Query), r.Filter)
	// Not filterable, private or unknown: no facet, so no values - the same gate the listing's facets pass
	a, ok := sc.attrBySlug[r.Slug]
	if !ok {
		return FacetValuesResult{}, nil
	}
	// One past the page, so a full page knows whether another follows
	values := facetValuesAgg(a, offset+limit+1)
	if search := clampFacetValuesSearch(r.Search); search != "" {
		include, ok := facetValueInclude(a, search)
		if !ok {
			return FacetValuesResult{}, nil
		}
		values["terms"].(map[string]any)["include"] = include
	}
	aggs := map[string]any{"facet_" + a.Slug: map[string]any{
		"filter": map[string]any{"bool": map[string]any{"filter": facetFilter(a.Slug, sc.facetBase(), sc.clauses)}},
		"aggs":   map[string]any{"values": values},
	}}
	body := map[string]any{
		"size":             0,
		"track_total_hits": false,
		"aggs": map[string]any{
			"facets_global": map[string]any{"global": map[string]any{}, "aggs": aggs},
		},
	}
	raw, err := i.client.SearchRawRouted(ctx, ProductIndex, i.routing(r.ChannelID), body)
	if err != nil {
		return FacetValuesResult{}, err
	}
	groups := parseFacetAggregations([]catalog.Attribute{a}, raw.Aggregations, 0)
	if len(groups) == 0 {
		return FacetValuesResult{}, nil
	}
	buckets := groups[0].Buckets
	if offset >= len(buckets) {
		return FacetValuesResult{}, nil
	}
	buckets = buckets[offset:]
	res := FacetValuesResult{}
	if len(buckets) > limit {
		buckets, res.HasMore = buckets[:limit], true
	}
	resolveBucketMeta(a, buckets)
	res.Buckets = buckets
	return res, nil
}

// The terms aggregation's include pattern for a typed search. A selectable attribute's bucket key is the display name, matched whatever its case; a scalar's is the slug the indexer derived, so the search is slugged the same way first. ok=false: nothing can match
func facetValueInclude(a catalog.Attribute, search string) (string, bool) {
	if a.InputType.AcceptsValues() {
		return ".*" + regexpLiteral(search, true) + ".*", true
	}
	slug := catalog.Slugify(search)
	if slug == "" {
		return "", false
	}
	return ".*" + regexpLiteral(slug, false) + ".*", true
}

// s as a Lucene regexp that matches it literally: everything that isn't a letter or digit is escaped, and with anyCase each cased letter becomes a two-way class, the engine having no case-insensitive flag for an aggregation's include
func regexpLiteral(s string, anyCase bool) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case anyCase && unicode.IsLetter(r) && unicode.ToLower(r) != unicode.ToUpper(r):
			b.WriteRune('[')
			b.WriteRune(unicode.ToLower(r))
			b.WriteRune(unicode.ToUpper(r))
			b.WriteRune(']')
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteRune('\\')
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Selectable attributes only, like this tier's facets - a scalar has no value rows to count, so it answers empty
func (e *PostgresEngine) FacetValues(ctx context.Context, r FacetValuesRequest) (FacetValuesResult, error) {
	limit, offset := clampFacetValuesPage(r.Limit, r.Offset)
	filterable, selected := e.resolveSelection(ctx, r.Filter)
	var target *catalog.Attribute
	for n := range filterable {
		if filterable[n].Slug == r.Slug {
			target = &filterable[n]
			break
		}
	}
	if target == nil {
		return FacetValuesResult{}, nil
	}
	others := make(map[uuid.UUID][]uuid.UUID, len(selected))
	for attrID, vals := range selected {
		if attrID != target.ID {
			others[attrID] = vals
		}
	}
	rows, err := e.catalog.FacetCounts(ctx, target.ID, catalog.FacetCountFilter{
		ChannelID:     r.ChannelID,
		Query:         r.Query,
		Locale:        r.Locale,
		CategoryIDs:   r.Filter.CategorySet(),
		CollectionID:  r.Filter.CollectionID,
		Kinds:         r.Filter.Kinds,
		ProductIDs:    r.Filter.ProductIDs,
		OtherSelected: others,
		ValueSearch:   clampFacetValuesSearch(r.Search),
		MaxValues:     int32(limit + 1),
		Offset:        int32(offset),
	})
	if err != nil {
		return FacetValuesResult{}, err
	}
	res := FacetValuesResult{}
	if len(rows) > limit {
		rows, res.HasMore = rows[:limit], true
	}
	res.Buckets = make([]FacetBucket, 0, len(rows))
	for _, b := range rows {
		res.Buckets = append(res.Buckets, FacetBucket{Value: b.Name, Slug: b.Slug, IsIndexable: b.IsIndexable, Count: b.Count})
	}
	return res, nil
}

func (t *TieredEngine) FacetValues(ctx context.Context, r FacetValuesRequest) (FacetValuesResult, error) {
	return tiered(ctx, t, "facet values", func(e Engine) (FacetValuesResult, error) {
		return e.FacetValues(ctx, r)
	})
}
