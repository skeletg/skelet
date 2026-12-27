package cms

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/blockkit"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// The pages a storefront shows a block on are found wherever the block can sit: at the top of a body, nested in a
// section, in another locale's body, in an experiment variant, or in a snippet the body refers to - and only on pages
// published on the channel asked about
func TestPublishedPagesWithBlockFindsEveryPlaceABlockCanSit(t *testing.T) {
	conn := testdb.Require(t)
	ctx := context.Background()
	sfx := uuid.NewString()[:8]
	one := func(query string, args ...any) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := conn.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatalf("seed: %v\n%s", err, query)
		}
		return id
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := conn.Exec(query, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, query)
		}
	}
	locale, second := "bp"+sfx[:6], "bq"+sfx[:6]
	exec(`INSERT INTO locales (code, name) VALUES ($1, $1), ($2, $2)`, locale, second)
	mine := one(`INSERT INTO channels (slug, name, currency_code) VALUES ($1, $1, 'USD') RETURNING id`, "bp-"+sfx)
	theirs := one(`INSERT INTO channels (slug, name, currency_code) VALUES ($1, $1, 'USD') RETURNING id`, "bp-other-"+sfx)
	pageType := one(`INSERT INTO cms_page_types (slug) VALUES ($1) RETURNING id`, "bp-"+sfx)
	inner, outer, loopA, loopB := "bp-inner-"+sfx, "bp-outer-"+sfx, "bp-loop-a-"+sfx, "bp-loop-b-"+sfx
	t.Cleanup(func() {
		_, _ = conn.Exec(`DELETE FROM cms_pages WHERE page_type_id = $1`, pageType)
		_, _ = conn.Exec(`DELETE FROM cms_page_types WHERE id = $1`, pageType)
		_, _ = conn.Exec(`DELETE FROM cms_snippets WHERE slug = ANY($1)`, []string{inner, outer, loopA, loopB})
		_, _ = conn.Exec(`DELETE FROM channels WHERE id = ANY($1)`, []uuid.UUID{mine, theirs})
		_, _ = conn.Exec(`DELETE FROM locales WHERE code = ANY($1)`, []string{locale, second})
	})

	const block = `{"id": "b1", "type": "company_reviews", "props": {"showList": true}}`
	const text = `{"id": "t1", "type": "rich_text", "props": {"html": "company_reviews"}}`
	ref := func(slug string) string { return `{"id": "r1", "type": "ref", "props": {"slug": "` + slug + `"}}` }
	doc := func(blocks string) string { return `{"version": 1, "blocks": [` + blocks + `]}` }
	// The block sits in a snippet, which another snippet embeds; two more refer to each other and hold nothing
	exec(`INSERT INTO cms_snippets (slug, name, blocks) VALUES ($1, $1, $2::jsonb), ($3, $3, $4::jsonb), ($5, $5, $6::jsonb), ($7, $7, $8::jsonb)`,
		inner, doc(block), outer, doc(ref(inner)), loopA, doc(ref(loopB)), loopB, doc(ref(loopA)))

	pages := map[string]uuid.UUID{}
	page := func(name string, published bool, bodies map[string]string) uuid.UUID {
		slug := "bp-" + sfx + "-" + name
		id := one(`INSERT INTO cms_pages (page_type_id, slug, url_path, base_path, is_published, workflow_state) VALUES ($1, $2, $2, $2, $3, 'published') RETURNING id`, pageType, slug, published)
		for code, body := range bodies {
			exec(`INSERT INTO cms_page_content (page_id, locale, title, body) VALUES ($1, $2, $3, $4::jsonb)`, id, code, name, body)
		}
		pages[name] = id
		return id
	}
	list := func(id, channel uuid.UUID, published, homepage bool) {
		exec(`INSERT INTO cms_page_channel_listings (page_id, channel_id, is_published, is_homepage) VALUES ($1, $2, $3, $4)`, id, channel, published, homepage)
	}

	list(page("top", true, map[string]string{locale: doc(block)}), mine, true, false)
	list(page("nested", true, map[string]string{locale: doc(`{"id": "s1", "type": "section", "props": {}, "blocks": [{"id": "c1", "type": "columns", "blocks": [` + block + `]}]}`)}), mine, true, true)
	list(page("second-locale", true, map[string]string{locale: doc(text), second: doc(block)}), mine, true, false)
	list(page("via-snippet", true, map[string]string{locale: doc(ref(inner))}), mine, true, false)
	list(page("via-nested-snippet", true, map[string]string{locale: doc(`{"id": "s2", "type": "section", "blocks": [` + ref(outer) + `]}`)}), mine, true, false)
	variant := page("variant", true, map[string]string{locale: doc(text)})
	exec(`INSERT INTO cms_page_variant_content (page_id, locale, variant_key, body) VALUES ($1, $2, 'b', $3::jsonb)`, variant, locale, doc(block))
	list(variant, mine, true, false)
	// Pages the channel's storefront does not show the block on
	list(page("mentions-it", true, map[string]string{locale: doc(text)}), mine, true, false)
	list(page("empty-snippets", true, map[string]string{locale: doc(ref(loopA))}), mine, true, false)
	list(page("unlisted-here", true, map[string]string{locale: doc(block)}), mine, false, false)
	list(page("draft", false, map[string]string{locale: doc(block)}), mine, true, false)
	page("listed-nowhere", true, map[string]string{locale: doc(block)})
	list(page("no-body", true, map[string]string{}), mine, true, false)
	// Another channel's, one of them shared with mine
	list(page("theirs", true, map[string]string{locale: doc(block)}), theirs, true, true)
	list(pages["top"], theirs, true, false)

	svc := &pageService{repo: NewRepository(db.New(conn), nil)}
	names := func(found []BlockPage) (all, home []string) {
		for _, p := range found {
			for name, id := range pages {
				if id == p.ID {
					all = append(all, name)
					if p.IsHomepage {
						home = append(home, name)
					}
				}
			}
		}
		slices.Sort(all)
		slices.Sort(home)
		return all, home
	}

	found, err := svc.PublishedPagesWithBlock(ctx, &mine, blockkit.TypeCompanyReviews)
	if err != nil {
		t.Fatal(err)
	}
	all, home := names(found)
	if want := []string{"nested", "second-locale", "top", "variant", "via-nested-snippet", "via-snippet"}; !slices.Equal(all, want) || len(found) != len(want) {
		t.Errorf("my channel's pages with the block = %v (%d rows), want %v", all, len(found), want)
	}
	if !slices.Equal(home, []string{"nested"}) {
		t.Errorf("my channel's home page among them = %v, want the nested one", home)
	}

	found, err = svc.PublishedPagesWithBlock(ctx, &theirs, blockkit.TypeCompanyReviews)
	if err != nil {
		t.Fatal(err)
	}
	if all, home := names(found); !slices.Equal(all, []string{"theirs", "top"}) || !slices.Equal(home, []string{"theirs"}) {
		t.Errorf("the other channel's pages = %v, home %v - want theirs and the shared one, theirs the home page", all, home)
	}

	// No channel named: every channel's, each page once, a home page anywhere marked as one. Other tests' pages may be
	// in the database, so only this test's are counted
	found, err = svc.PublishedPagesWithBlock(ctx, nil, blockkit.TypeCompanyReviews)
	if err != nil {
		t.Fatal(err)
	}
	all, home = names(found)
	if want := []string{"nested", "second-locale", "theirs", "top", "variant", "via-nested-snippet", "via-snippet"}; !slices.Equal(all, want) {
		t.Errorf("every channel's pages with the block = %v, want %v", all, want)
	}
	if !slices.Equal(home, []string{"nested", "theirs"}) {
		t.Errorf("home pages among them = %v, want the two", home)
	}

	if found, err := svc.PublishedPagesWithBlock(ctx, &mine, "no_such_block_"+sfx); err != nil || len(found) != 0 {
		t.Errorf("a block type on no page found %d pages (%v)", len(found), err)
	}
}
