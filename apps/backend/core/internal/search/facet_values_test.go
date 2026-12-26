package search

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
)

func bucketRows(n int) []catalog.FacetBucketCount {
	rows := make([]catalog.FacetBucketCount, n)
	for i := range rows {
		rows[i] = catalog.FacetBucketCount{ValueID: uuid.New(), Slug: "v" + strconv.Itoa(i), Name: "V" + strconv.Itoa(i), Count: int64(n - i)}
	}
	return rows
}

// A page is asked for with one value to spare: that spare is the only way to know another page follows, and it must never reach the caller
func TestPostgresFacetValuesPagesAndReportsMore(t *testing.T) {
	brand := selectable("Brand", "brand", "acme")
	colour := selectable("Colour", "colour", "red")
	fc := &fakeCatalog{attrs: []catalog.Attribute{brand, colour}, facetRows: bucketRows(30)}
	e := NewPostgresEngine(fc, nil)

	res, err := e.FacetValues(context.Background(), FacetValuesRequest{
		ChannelID: uuid.New(), Locale: "en", Slug: "brand", Search: "  ac ", Limit: 10, Offset: 20,
		Filter: BrowseFilter{AttributeIn: []AttributeIn{{Slug: "brand", Values: []string{"acme"}}, {Slug: "colour", Values: []string{"red"}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Buckets) != 10 || !res.HasMore {
		t.Fatalf("got %d buckets, hasMore=%v - want 10 and true", len(res.Buckets), res.HasMore)
	}
	if fc.lastFacet.MaxValues != 11 || fc.lastFacet.Offset != 20 || fc.lastFacet.ValueSearch != "ac" {
		t.Fatalf("asked the catalog for max=%d offset=%d search=%q, want 11/20/ac", fc.lastFacet.MaxValues, fc.lastFacet.Offset, fc.lastFacet.ValueSearch)
	}
	// Brand's own selection is left out, as on the facet - colour's still narrows
	if _, own := fc.lastFacet.OtherSelected[brand.ID]; own || len(fc.lastFacet.OtherSelected[colour.ID]) != 1 {
		t.Fatalf("other selections = %+v, want colour only", fc.lastFacet.OtherSelected)
	}

	fc.facetRows = bucketRows(10)
	if res, _ := e.FacetValues(context.Background(), FacetValuesRequest{Slug: "brand", Limit: 10}); len(res.Buckets) != 10 || res.HasMore {
		t.Fatalf("an exactly full last page reported hasMore=%v with %d buckets", res.HasMore, len(res.Buckets))
	}
}

// The same gate the facets pass - a private or non-selectable attribute has no facet on this tier, so asking for its values by slug must not become a way to read them
func TestPostgresFacetValuesRefusesWhatIsNotAFacet(t *testing.T) {
	private := selectable("Margin tier", "margin-tier", "a")
	private.IsPublic = false
	scalar := catalog.Attribute{ID: uuid.New(), Slug: "material", Filterable: true, IsPublic: true, InputType: catalog.InputTypePlainText}
	fc := &fakeCatalog{attrs: []catalog.Attribute{private, scalar}}
	e := NewPostgresEngine(fc, nil)
	for _, slug := range []string{"margin-tier", "material", "nonexistent"} {
		res, err := e.FacetValues(context.Background(), FacetValuesRequest{Slug: slug})
		if err != nil || len(res.Buckets) != 0 || res.HasMore {
			t.Errorf("%s: got %d buckets, err=%v", slug, len(res.Buckets), err)
		}
	}
	if len(fc.seen) != 0 {
		t.Fatalf("the catalog was asked to count %d attributes that are not facets", len(fc.seen))
	}
}

// The listing's facets are cut at the cap and say so - without the flag the storefront can't tell a facet with 50 values from one with 5000
func TestPostgresFacetsReportACutList(t *testing.T) {
	brand := selectable("Brand", "brand", "acme")
	fc := &fakeCatalog{attrs: []catalog.Attribute{brand}, facetRows: bucketRows(80)}
	res, err := NewPostgresEngine(fc, nil).BrowseProducts(context.Background(), uuid.New(), "en", "", BrowseFilter{}, "", 24, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Facets) != 1 || len(res.Facets[0].Buckets) != 50 || !res.Facets[0].HasMore {
		t.Fatalf("facets = %+v, want one of 50 buckets with HasMore", res.Facets)
	}
	fc.facetRows = bucketRows(50)
	res, _ = NewPostgresEngine(fc, nil).BrowseProducts(context.Background(), uuid.New(), "en", "", BrowseFilter{}, "", 24, 0, nil)
	if res.Facets[0].HasMore {
		t.Fatal("a facet with exactly the cap's worth of values reported more")
	}
}

func TestClampFacetValuesPage(t *testing.T) {
	for _, c := range []struct{ limit, offset, wantLimit, wantOffset int }{
		{0, 0, 50, 0},
		{-5, -5, 50, 0},
		{1000, 0, 200, 0},
		{200, 4900, 200, 4800}, // the window ends at 5000, so the last reachable page is served rather than an empty one
		{10, 30, 10, 30},
	} {
		l, o := clampFacetValuesPage(c.limit, c.offset)
		if l != c.wantLimit || o != c.wantOffset {
			t.Errorf("clamp(%d, %d) = %d, %d - want %d, %d", c.limit, c.offset, l, o, c.wantLimit, c.wantOffset)
		}
	}
}

// What the shopper typed goes into a regexp the cluster runs, so every character must match itself and nothing else. Lucene's syntax differs from Go's only in operators this never emits, so Go's engine stands in
func TestFacetValueIncludeMatchesLiterally(t *testing.T) {
	sel := selectable("Brand", "brand")
	for _, c := range []struct {
		search string
		value  string
		want   bool
	}{
		{"mich", "Michelin", true},
		{"MICH", "michelin", true},
		{"a.c", "a.c tyres", true},
		{"a.c", "abc tyres", false},
		{".*", "anything", false},
		{"(x|y)", "x", false},
		{"é", "Café", true},
		{"É", "Café", true},
		{"r+", "R+ Line", true},
	} {
		pat, ok := facetValueInclude(sel, c.search)
		if !ok {
			t.Fatalf("%q: no pattern", c.search)
		}
		if got := regexp.MustCompile("^(?:" + pat + ")$").MatchString(c.value); got != c.want {
			t.Errorf("search %q against %q = %v, want %v (pattern %s)", c.search, c.value, got, c.want, pat)
		}
	}

	// A scalar's bucket key is the slug the indexer derived, so the search is slugged the same way
	scalar := catalog.Attribute{Slug: "material", InputType: catalog.InputTypePlainText}
	if pat, ok := facetValueInclude(scalar, "Merino Wool"); !ok || pat != `.*merino\-wool.*` {
		t.Errorf("scalar pattern = %q, %v", pat, ok)
	}
	if _, ok := facetValueInclude(scalar, "!!!"); ok {
		t.Error("a search with nothing sluggable in it must match nothing, not everything")
	}
	if got := len([]rune(clampFacetValuesSearch(string(make([]rune, 500))))); got > facetValuesSearchMaxRunes {
		t.Errorf("search kept %d runes", got)
	}
}

func TestTieredEngineFacetValuesFallsBack(t *testing.T) {
	primary := &stubEngine{name: "primary", err: errors.New("down")}
	backup := &stubEngine{name: "backup", total: 1}
	res, err := NewTieredEngine(primary, backup, nil).FacetValues(context.Background(), FacetValuesRequest{Slug: "brand"})
	if err != nil || !res.HasMore || primary.calls != 1 || backup.calls != 1 {
		t.Fatalf("res=%+v err=%v primary=%d backup=%d", res, err, primary.calls, backup.calls)
	}
}

// A selected value the cap cut must come back in its own panel: without it the shopper sees the filter working, no ticked box for it, and nothing to untick
func TestParseFacetAggregationsKeepsSelectedValuesPastTheCap(t *testing.T) {
	brand := selectable("Brand", "brand")
	raw := map[string]json.RawMessage{"facets_global": json.RawMessage(`{"facet_brand":{
		"values":{"buckets":[{"key":"A","doc_count":9},{"key":"B","doc_count":8},{"key":"C","doc_count":7}]},
		"picked":{"buckets":[{"key":"B","doc_count":8},{"key":"Z","doc_count":1}]}}}`)}

	got := parseFacetAggregations([]catalog.Attribute{brand}, raw, 2)
	if len(got) != 1 || !got[0].HasMore {
		t.Fatalf("groups = %+v, want one marked HasMore", got)
	}
	var names []string
	for _, b := range got[0].Buckets {
		names = append(names, b.Value)
	}
	// The cap's two, then Z - B was already there and must not repeat
	if !slices.Equal(names, []string{"A", "B", "Z"}) {
		t.Fatalf("buckets = %v, want [A B Z]", names)
	}
	// Zero leaves the list whole - what a FacetValues page asks for
	if whole := parseFacetAggregations([]catalog.Attribute{brand}, raw, 0); len(whole[0].Buckets) != 4 || whole[0].HasMore {
		t.Fatalf("uncapped = %+v", whole[0])
	}
}

func TestBuildFacetAggregationsCountsTheSelection(t *testing.T) {
	brand, colour := selectable("Brand", "brand"), selectable("Colour", "colour")
	clauses := []taggedFilter{{tag: "brand", clause: "brand-clause", values: []string{"Acme", "Zed"}}, {tag: "_category", clause: "category-clause"}}
	aggs := buildFacetAggregations([]catalog.Attribute{brand, colour}, []any{"base"}, clauses, 51)

	sub := aggs["facet_brand"].(map[string]any)["aggs"].(map[string]any)
	picked, ok := sub["picked"].(map[string]any)
	if !ok {
		t.Fatal("a facet with a selection has no picked aggregation")
	}
	terms := picked["terms"].(map[string]any)
	if !slices.Equal(terms["include"].([]string), []string{"Acme", "Zed"}) || terms["size"] != 2 {
		t.Fatalf("picked terms = %+v", terms)
	}
	if sub["values"].(map[string]any)["terms"].(map[string]any)["size"] != 51 {
		t.Fatal("the values aggregation lost its size")
	}
	// Brand is counted without its own clause; colour, with nothing selected, with every clause and no picked
	if f := aggs["facet_brand"].(map[string]any)["filter"].(map[string]any)["bool"].(map[string]any)["filter"].([]any); !slices.Equal(f, []any{"base", "category-clause"}) {
		t.Fatalf("brand filter = %v", f)
	}
	colourAgg := aggs["facet_colour"].(map[string]any)
	if _, has := colourAgg["aggs"].(map[string]any)["picked"]; has {
		t.Fatal("a facet with nothing selected asked for a picked aggregation")
	}
	if f := colourAgg["filter"].(map[string]any)["bool"].(map[string]any)["filter"].([]any); len(f) != 3 {
		t.Fatalf("colour filter = %v", f)
	}
}

func TestPostgresFacetsKeepSelectedValuesPastTheCap(t *testing.T) {
	brand := selectable("Brand", "brand", "rare")
	fc := &fakeCatalog{attrs: []catalog.Attribute{brand}, facetRows: bucketRows(80)}
	res, err := NewPostgresEngine(fc, nil).BrowseProducts(context.Background(), uuid.New(), "en", "",
		BrowseFilter{AttributeIn: []AttributeIn{{Slug: "brand", Values: []string{"rare"}}}}, "", 24, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The second count is asked for exactly the cut value - the fake answers with its first row, which is enough to see it appended
	if got := fc.lastFacet.OnlyValueIDs; len(got) != 1 || got[0] != brand.Values[0].ID {
		t.Fatalf("the cut selection was not counted back in: OnlyValueIDs = %v", got)
	}
	if len(res.Facets[0].Buckets) != 51 || !res.Facets[0].HasMore {
		t.Fatalf("got %d buckets, hasMore=%v - want the cap's 50 plus the selected one", len(res.Facets[0].Buckets), res.Facets[0].HasMore)
	}
}
