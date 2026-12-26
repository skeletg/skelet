package catalog

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// A facet panel shows at most MaxValues buckets, so which ones get cut matters - ordering by sort_order then truncating drops by POSITION, which on a high-cardinality attribute silently hides the biggest buckets: measured on a 141-value attribute it kept a 193-product value and dropped a 901-product one while the index (a terms agg, so count-ordered) kept the big one, two engines disagreeing about which filters exist - gated on DATABASE_URL because the ordering is in the SQL, and the engine-level test couldn't see this because its fake catalog replaces the very query that does the ordering
func TestFacetCountsKeepsTheBiggestBuckets(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()

	var channelID uuid.UUID
	if err := conn.QueryRow(`SELECT id FROM channels ORDER BY created_at LIMIT 1`).Scan(&channelID); err != nil {
		t.Skipf("no channel: %v", err)
	}

	txn, err := conn.BeginTx(ctx, nil) // always rolled back, so the test leaves no rows behind and can run against a populated database
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txn.Rollback() }()

	// A product type of its own, inside the transaction - a freshly migrated database has none
	var productTypeID uuid.UUID
	if err := txn.QueryRow(
		`INSERT INTO catalog_product_types (slug, name) VALUES ('facet-order-test', 'Facet Order Test') RETURNING id`,
	).Scan(&productTypeID); err != nil {
		t.Fatal(err)
	}

	var attrID uuid.UUID
	if err := txn.QueryRow(
		`INSERT INTO catalog_attributes (slug, name, input_type, filterable)
		 VALUES ('facet-order-test', 'Facet Order Test', 'dropdown', true) RETURNING id`,
	).Scan(&attrID); err != nil {
		t.Fatal(err)
	}

	// Value i gets i products AND sort_order i so the two orderings disagree as much as possible - by position the first buckets are the emptiest, by popularity the fullest, and a fixture where the two agree would pass either way
	const values = 12
	valueIDs := make([]uuid.UUID, values+1)
	for i := 1; i <= values; i++ {
		if err := txn.QueryRow(
			`INSERT INTO catalog_attribute_values (attribute_id, slug, name, value, sort_order)
			 VALUES ($1, 'v' || $2::text, 'V' || $2::text, 'V' || $2::text, $3) RETURNING id`,
			attrID, strconv.Itoa(i), i,
		).Scan(&valueIDs[i]); err != nil {
			t.Fatal(err)
		}
		for n := 0; n < i; n++ {
			var pid uuid.UUID
			if err := txn.QueryRow(
				`INSERT INTO catalog_products (product_type_id, sku, url, kind)
				 VALUES ($1, 'FACETORD-' || $2::text || '-' || $3::text, 'facetord-' || $2::text || '-' || $3::text, 'simple')
				 RETURNING id`, productTypeID, strconv.Itoa(i), strconv.Itoa(n),
			).Scan(&pid); err != nil {
				t.Fatal(err)
			}
			if _, err := txn.Exec(
				`INSERT INTO catalog_product_channel_listings (product_id, channel_id, is_published)
				 VALUES ($1, $2, true)`, pid, channelID); err != nil {
				t.Fatal(err)
			}
			if _, err := txn.Exec(
				`INSERT INTO catalog_product_attribute_values (product_id, attribute_id, attribute_value_id)
				 VALUES ($1, $2, $3)`, pid, attrID, valueIDs[i]); err != nil {
				t.Fatal(err)
			}
		}
	}

	const maxValues = 4
	rows, err := db.New(txn).BrowseFacetCountsFallback(ctx, db.BrowseFacetCountsFallbackParams{
		TargetAttributeID: attrID,
		ChannelID:         channelID,
		Kinds:             []string{},
		Search:            "",
		OtherValueIds:     []uuid.UUID{},
		OtherAttrCount:    0,
		MaxValues:         maxValues,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != maxValues {
		t.Fatalf("got %d buckets, want %d", len(rows), maxValues)
	}
	// The four biggest are values 12, 11, 10, 9 - and they must come back in that order, since the index returns count-descending and the tiers have to agree
	want := []int64{12, 11, 10, 9}
	for n, row := range rows {
		if row.ProductCount != want[n] {
			t.Errorf("bucket %d = %s with %d products, want %d - truncated by position rather than popularity",
				n, row.Slug, row.ProductCount, want[n])
		}
	}

	// The page after it carries on in the same order - what a filter's "more values" asks for, so a gap or a repeat here is a value the shopper never sees or sees twice
	page := func(search string, offset int32) []int64 {
		t.Helper()
		got, err := db.New(txn).BrowseFacetCountsFallback(ctx, db.BrowseFacetCountsFallbackParams{
			TargetAttributeID: attrID, ChannelID: channelID, Kinds: []string{}, OtherValueIds: []uuid.UUID{},
			MaxValues: maxValues, ValueSearch: search, ValueOffset: offset,
		})
		if err != nil {
			t.Fatal(err)
		}
		counts := make([]int64, len(got))
		for n, row := range got {
			counts[n] = row.ProductCount
		}
		return counts
	}
	if got := page("", maxValues); !slices.Equal(got, []int64{8, 7, 6, 5}) {
		t.Errorf("second page = %v, want [8 7 6 5]", got)
	}
	// A typed search narrows the VALUES by name, whatever the case, and leaves their counts alone: V1, V10, V11 and V12 contain "v1"
	if got := page("v1", 0); !slices.Equal(got, []int64{12, 11, 10, 1}) {
		t.Errorf(`values matching "v1" = %v, want [12 11 10 1]`, got)
	}
	// LIKE wildcards in what the shopper typed are literal - "%" must not match every value
	if got := page("%", 0); len(got) != 0 {
		t.Errorf(`values matching "%%" = %v, want none`, got)
	}
}

// the grid and every facet count narrow to the products given, and none given lists everything as before
func TestTheFallbackListingNarrowsToTheProductsItIsGiven(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	var channelID uuid.UUID
	if err := conn.QueryRow(`SELECT id FROM channels ORDER BY created_at LIMIT 1`).Scan(&channelID); err != nil {
		t.Skipf("no channel: %v", err)
	}
	txn, err := conn.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = txn.Rollback() }()

	var typeID, attrID, valueID uuid.UUID
	if err := txn.QueryRow(`INSERT INTO catalog_product_types (slug, name) VALUES ('narrow-test', 'Narrow Test') RETURNING id`).Scan(&typeID); err != nil {
		t.Fatal(err)
	}
	if err := txn.QueryRow(`INSERT INTO catalog_attributes (slug, name, input_type, filterable) VALUES ('narrow-test', 'Narrow Test', 'dropdown', true) RETURNING id`).Scan(&attrID); err != nil {
		t.Fatal(err)
	}
	if err := txn.QueryRow(`INSERT INTO catalog_attribute_values (attribute_id, slug, name, value) VALUES ($1, 'navy', 'Navy', 'Navy') RETURNING id`, attrID).Scan(&valueID); err != nil {
		t.Fatal(err)
	}
	products := make([]uuid.UUID, 3)
	for i := range products {
		if err := txn.QueryRow(`INSERT INTO catalog_products (product_type_id, sku, url, kind) VALUES ($1, 'NARROW-' || $2::text, 'narrow-' || $2::text, 'simple') RETURNING id`, typeID, strconv.Itoa(i)).Scan(&products[i]); err != nil {
			t.Fatal(err)
		}
		if _, err := txn.Exec(`INSERT INTO catalog_product_channel_listings (product_id, channel_id, is_published) VALUES ($1, $2, true)`, products[i], channelID); err != nil {
			t.Fatal(err)
		}
		if _, err := txn.Exec(`INSERT INTO catalog_product_attribute_values (product_id, attribute_id, attribute_value_id) VALUES ($1, $2, $3)`, products[i], attrID, valueID); err != nil {
			t.Fatal(err)
		}
	}
	q := db.New(txn)
	given := products[:2]
	grid, err := q.BrowseProductsFallback(ctx, db.BrowseProductsFallbackParams{ChannelID: channelID, Kinds: []string{}, AttrValueIds: []uuid.UUID{}, ProductIds: given, Lim: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(grid) != 2 || grid[0].TotalCount != 2 {
		t.Fatalf("narrowed grid has %d rows - want the two products given", len(grid))
	}
	for _, ids := range [][]uuid.UUID{given, nil} {
		buckets, err := q.BrowseFacetCountsFallback(ctx, db.BrowseFacetCountsFallbackParams{TargetAttributeID: attrID, ChannelID: channelID, Kinds: []string{}, OtherValueIds: []uuid.UUID{}, ProductIds: ids, MaxValues: 10})
		if err != nil {
			t.Fatal(err)
		}
		want := int64(2)
		if ids == nil {
			want = 3
		}
		if len(buckets) != 1 || buckets[0].ProductCount != want {
			t.Errorf("given %d products, the facet counted %+v - want %d", len(ids), buckets, want)
		}
	}
}
