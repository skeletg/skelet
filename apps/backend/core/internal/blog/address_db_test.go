package blog

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/internal/urlrewrite"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// A rewriter every write of which fails. What the save does about it is the test
type brokenRewriter struct{ err error }

func (b brokenRewriter) SyncCanonical(context.Context, string, uuid.UUID, string) error {
	return b.err
}

func (b brokenRewriter) CreateRedirect(context.Context, string, string, uuid.UUID, int) error {
	return b.err
}

func (b brokenRewriter) DeleteAllForEntity(context.Context, string, uuid.UUID) error {
	return b.err
}

var errRewritesDown = errors.New("rewrites are down")

// Two services over one database: ok writes real addresses, bad has a rewriter that fails
type addressRig struct {
	t       *testing.T
	conn    *sql.DB
	ok, bad *Service
	rewrite *urlrewrite.Service
	bus     *events.Bus
	changed *atomic.Int32 // url-rewrite events that reached a subscriber
	sfx     string
}

func newAddressRig(t *testing.T) *addressRig {
	t.Helper()
	conn := testdb.Require(t)
	q, tx := db.New(conn), txrunner.New(conn)
	bus := events.NewBus()
	var changed atomic.Int32
	bus.Subscribe(urlrewrite.EventChanged, func(context.Context, events.Event) error {
		changed.Add(1)
		return nil
	})
	rw := urlrewrite.NewService(urlrewrite.NewRepository(q))
	rw.SetEventBus(bus)
	r := &addressRig{
		t: t, conn: conn, rewrite: rw, bus: bus, changed: &changed, sfx: uuid.NewString()[:8],
		ok:  NewService(Deps{Repo: NewRepository(q, tx), Tx: tx, URLRewrites: rw}),
		bad: NewService(Deps{Repo: NewRepository(q, tx), Tx: tx, URLRewrites: brokenRewriter{errRewritesDown}}),
	}
	t.Cleanup(func() {
		like := "adr-" + r.sfx + "%"
		for _, table := range []string{"blog_posts", "blog_tags", "blog_authors"} {
			_, _ = conn.Exec(`DELETE FROM `+table+` WHERE slug LIKE $1`, like)
		}
		_, _ = conn.Exec(`DELETE FROM blog_categories WHERE slug LIKE $1 AND parent_id IS NOT NULL`, like)
		_, _ = conn.Exec(`DELETE FROM blog_categories WHERE slug LIKE $1`, like)
		_, _ = conn.Exec(`DELETE FROM url_rewrites WHERE request_path LIKE $1`, "blog/%adr-"+r.sfx+"%")
	})
	return r
}

func (r *addressRig) slug(name string) string { return "adr-" + r.sfx + "-" + name }

func (r *addressRig) count(query string, args ...any) int {
	r.t.Helper()
	var n int
	if err := r.conn.QueryRow(query, args...).Scan(&n); err != nil {
		r.t.Fatalf("%v\n%s", err, query)
	}
	return n
}

func (r *addressRig) text(query string, args ...any) string {
	r.t.Helper()
	var s string
	if err := r.conn.QueryRow(query, args...).Scan(&s); err != nil {
		r.t.Fatalf("%v\n%s", err, query)
	}
	return s
}

// The record's rewrites as "<redirect type> <path>", canonical (0) first
func (r *addressRig) addresses(id uuid.UUID) []string {
	r.t.Helper()
	rows, err := r.conn.Query(`SELECT redirect_type::text || ' ' || request_path FROM url_rewrites WHERE entity_id = $1 ORDER BY redirect_type, request_path`, id)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// How many url-rewrite events have been delivered, once the bus has nothing left in flight
func (r *addressRig) events() int32 {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.bus.WaitIdle(ctx); err != nil {
		r.t.Fatal(err)
	}
	return r.changed.Load()
}

func (r *addressRig) wantAddresses(what string, id uuid.UUID, want ...string) {
	r.t.Helper()
	if got := r.addresses(id); !slices.Equal(got, want) {
		r.t.Errorf("%s: addresses = %q, want %q", what, got, want)
	}
}

// The four kinds, each created through svc under the given slug
func (r *addressRig) creators(svc *Service) map[string]func(slug string) (uuid.UUID, error) {
	ctx := context.Background()
	return map[string]func(string) (uuid.UUID, error){
		"blog_posts": func(slug string) (uuid.UUID, error) {
			p, err := svc.CreatePost(ctx, CreatePostInput{Slug: slug, Status: PostStatusDraft, Locale: "en", Title: "A post"})
			return p.ID, err
		},
		"blog_categories": func(slug string) (uuid.UUID, error) {
			c, err := svc.CreateCategory(ctx, CreateCategoryInput{Slug: slug, Locale: "en", Name: "A category"})
			return c.ID, err
		},
		"blog_tags": func(slug string) (uuid.UUID, error) {
			tag, err := svc.CreateTag(ctx, CreateTagInput{Slug: slug})
			return tag.ID, err
		},
		"blog_authors": func(slug string) (uuid.UUID, error) {
			a, err := svc.CreateAuthor(ctx, CreateAuthorInput{Slug: slug, DisplayName: "An author"})
			return a.ID, err
		},
	}
}

func (r *addressRig) rename(svc *Service, table string, id uuid.UUID, slug string) error {
	ctx := context.Background()
	var err error
	switch table {
	case "blog_posts":
		_, err = svc.UpdatePost(ctx, UpdatePostInput{ID: id, Slug: &slug})
	case "blog_categories":
		_, err = svc.UpdateCategory(ctx, UpdateCategoryInput{ID: id, Slug: &slug})
	case "blog_tags":
		_, err = svc.UpdateTag(ctx, UpdateTagInput{ID: id, Slug: &slug})
	case "blog_authors":
		_, err = svc.UpdateAuthor(ctx, UpdateAuthorInput{ID: id, Slug: &slug})
	}
	return err
}

func (r *addressRig) remove(svc *Service, table string, id uuid.UUID) error {
	ctx := context.Background()
	switch table {
	case "blog_posts":
		return svc.DeletePost(ctx, id)
	case "blog_categories":
		return svc.DeleteCategory(ctx, id)
	case "blog_tags":
		return svc.DeleteTag(ctx, id)
	default:
		return svc.DeleteAuthor(ctx, id)
	}
}

// The address used to be written after the row had committed, and its error dropped: a post could be saved that no storefront URL reached, with nothing said to the admin and nothing in the log
func TestNothingIsSavedWithoutItsStorefrontAddress(t *testing.T) {
	r := newAddressRig(t)
	for table, create := range r.creators(r.bad) {
		slug := r.slug("new")
		if _, err := create(slug); !errors.Is(err, errRewritesDown) {
			t.Errorf("%s: create answered %v, want the rewriter's own error", table, err)
		}
		if n := r.count(`SELECT count(*) FROM `+table+` WHERE slug = $1`, slug); n != 0 {
			t.Errorf("%s: %d row(s) saved with no address", table, n)
		}
	}
}

func TestARenameThatCannotMoveItsAddressIsUndone(t *testing.T) {
	r := newAddressRig(t)
	for table, create := range r.creators(r.ok) {
		was := r.slug("was")
		id, err := create(was)
		if err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		before := r.addresses(id)
		if len(before) != 1 {
			t.Fatalf("%s: a new record has addresses %q, want its one canonical", table, before)
		}
		if err := r.rename(r.bad, table, id, r.slug("now")); !errors.Is(err, errRewritesDown) {
			t.Errorf("%s: rename answered %v, want the rewriter's own error", table, err)
		}
		if got := r.text(`SELECT slug FROM `+table+` WHERE id = $1`, id); got != was {
			t.Errorf("%s: slug is %q after a rename whose address could not move, want %q", table, got, was)
		}
		r.wantAddresses(table, id, before...)
	}
}

func TestADeleteThatCannotDropItsAddressIsUndone(t *testing.T) {
	r := newAddressRig(t)
	for table, create := range r.creators(r.ok) {
		id, err := create(r.slug("kept"))
		if err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if err := r.remove(r.bad, table, id); !errors.Is(err, errRewritesDown) {
			t.Errorf("%s: delete answered %v, want the rewriter's own error", table, err)
		}
		if n := r.count(`SELECT count(*) FROM `+table+` WHERE id = $1`, id); n != 1 {
			t.Errorf("%s: the row is gone and its address still answers", table)
		}
	}
}

// With the real rewriter: an address another record holds refuses the save as a conflict that names the path, and nothing of the save is left behind - no row, no rewrite, no event
func TestATakenAddressRefusesTheSaveAndSaysWhich(t *testing.T) {
	r := newAddressRig(t)
	ctx := context.Background()
	taken, moved := r.slug("taken"), r.slug("moved")

	first, err := r.ok.CreatePost(ctx, CreatePostInput{Slug: taken, Status: PostStatusDraft, Locale: "en", Title: "First"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.rename(r.ok, "blog_posts", first.ID, moved); err != nil {
		t.Fatal(err)
	}
	// The first post left a 301 at its old address, so the slug is free and the address is not
	r.wantAddresses("the renamed post", first.ID, "0 blog/"+moved, "301 blog/"+taken)
	base := r.events()

	refused := func(what string, err error) {
		t.Helper()
		if apperr.CodeOf(err) != "URL_PATH_TAKEN" || apperr.ClassOf(err) != apperr.ClassConflict {
			t.Errorf("%s answered %v (%s, %v), want URL_PATH_TAKEN as a conflict", what, err, apperr.CodeOf(err), apperr.ClassOf(err))
			return
		}
		if !strings.Contains(err.Error(), "blog/"+taken) {
			t.Errorf("%s: %q does not name the address that is taken", what, err)
		}
	}

	_, err = r.ok.CreatePost(ctx, CreatePostInput{Slug: taken, Status: PostStatusDraft, Locale: "en", Title: "Second"})
	refused("a create onto a taken address", err)
	if n := r.count(`SELECT count(*) FROM blog_posts WHERE slug = $1`, taken); n != 0 {
		t.Errorf("%d post(s) saved at a slug whose address is another record's", n)
	}

	other := r.slug("other")
	third, err := r.ok.CreatePost(ctx, CreatePostInput{Slug: other, Status: PostStatusDraft, Locale: "en", Title: "Third"})
	if err != nil {
		t.Fatal(err)
	}
	afterThird := r.events()
	if afterThird == base {
		t.Fatal("a saved post published no url-rewrite event - the rig cannot tell a held event from none")
	}
	refused("a rename onto a taken address", r.rename(r.ok, "blog_posts", third.ID, taken))
	if got := r.text(`SELECT slug FROM blog_posts WHERE id = $1`, third.ID); got != other {
		t.Errorf("slug is %q after a refused rename, want %q", got, other)
	}
	r.wantAddresses("the post whose rename was refused", third.ID, "0 blog/"+other)
	if got := r.events(); got != afterThird {
		t.Errorf("%d url-rewrite event(s) published by saves that were rolled back", got-afterThird)
	}
}

// A category's path is its parent's plus its own slug, so a rename moves the whole tree under it. The tree and its addresses move together: one address in it that cannot be written leaves every row and every rewrite where it was, and tells no subscriber otherwise
func TestACategoryTreeMovesWithAllItsAddressesOrNotAtAll(t *testing.T) {
	r := newAddressRig(t)
	ctx := context.Background()
	parentSlug, childSlug := r.slug("parent"), r.slug("child")
	parent, err := r.ok.CreateCategory(ctx, CreateCategoryInput{Slug: parentSlug, Locale: "en", Name: "Parent"})
	if err != nil {
		t.Fatal(err)
	}
	child, err := r.ok.CreateCategory(ctx, CreateCategoryInput{Slug: childSlug, ParentID: &parent.ID, Locale: "en", Name: "Child"})
	if err != nil {
		t.Fatal(err)
	}
	parentPath, childPath := "blog/category/"+parentSlug, "blog/category/"+parentSlug+"/"+childSlug
	r.wantAddresses("the parent", parent.ID, "0 "+parentPath)
	r.wantAddresses("the child", child.ID, "0 "+childPath)

	// Somebody else's redirect sits where the child would land, so the parent's own move succeeds and the child's fails
	blocked := r.slug("blocked")
	squatter := uuid.New()
	if err := r.rewrite.CreateRedirect(ctx, "blog/category/"+blocked+"/"+childSlug, entityTag, squatter, 301); err != nil {
		t.Fatal(err)
	}
	base := r.events()

	err = r.rename(r.ok, "blog_categories", parent.ID, blocked)
	if apperr.CodeOf(err) != "URL_PATH_TAKEN" || !strings.Contains(err.Error(), "blog/category/"+blocked+"/"+childSlug) {
		t.Errorf("a move whose child lands on a taken address answered %v, want URL_PATH_TAKEN naming the child's address", err)
	}
	if got := r.text(`SELECT slug || ' ' || url_path FROM blog_categories WHERE id = $1`, parent.ID); got != parentSlug+" "+parentPath {
		t.Errorf("the parent is %q after a move that failed below it, want it untouched", got)
	}
	if got := r.text(`SELECT url_path FROM blog_categories WHERE id = $1`, child.ID); got != childPath {
		t.Errorf("the child's path is %q after a move that failed, want %q", got, childPath)
	}
	r.wantAddresses("the parent after the failed move", parent.ID, "0 "+parentPath)
	r.wantAddresses("the child after the failed move", child.ID, "0 "+childPath)
	if got := r.events(); got != base {
		t.Errorf("%d url-rewrite event(s) published for a move that was rolled back", got-base)
	}

	free := r.slug("free")
	if err := r.rename(r.ok, "blog_categories", parent.ID, free); err != nil {
		t.Fatalf("a move onto free addresses: %v", err)
	}
	r.wantAddresses("the parent after the move", parent.ID, "0 blog/category/"+free, "301 "+parentPath)
	r.wantAddresses("the child after the move", child.ID, "0 blog/category/"+free+"/"+childSlug, "301 "+childPath)
	if got := r.text(`SELECT url_path FROM blog_categories WHERE id = $1`, child.ID); got != "blog/category/"+free+"/"+childSlug {
		t.Errorf("the child's path is %q after its parent moved", got)
	}
	if got := r.events(); got == base {
		t.Error("a move that committed published no url-rewrite event")
	}

	if err := r.ok.DeleteCategory(ctx, child.ID); err != nil {
		t.Fatal(err)
	}
	r.wantAddresses("the deleted child", child.ID)
}
