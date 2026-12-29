package medialibrary

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

const day = 24 * time.Hour

// The sweeps over the real table, so what they leave alone is the queries' doing, and two stores held in memory
type sweepRig struct {
	t           *testing.T
	ctx         context.Context
	svc         *Service
	open, vault *memStore
	tx          *sql.Tx
	product     uuid.UUID
}

func newSweepRig(t *testing.T) *sweepRig {
	t.Helper()
	tx, err := testdb.Require(t).Begin()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	r := &sweepRig{t: t, ctx: context.Background(), open: newMemStore(), vault: newMemStore(), tx: tx}
	r.vault.private, r.vault.modified = true, map[string]time.Time{}
	r.svc = NewService(NewRepository(db.New(tx)), r.open, "")
	r.svc.SetPrivateStore(r.vault)
	// The rows a cloned database starts with are not this test's to count
	r.exec(`DELETE FROM media_assets WHERE directory_prefix LIKE 'reviews/%' OR object_key LIKE 'product-options/%'`)
	tag := uuid.NewString()[:8]
	typeID := r.id(`INSERT INTO catalog_product_types (slug, name) VALUES ($1, 'T') RETURNING id`, "sw-"+tag)
	r.product = r.id(`INSERT INTO catalog_products (product_type_id, sku, url, kind) VALUES ($1, $2, $2, 'simple') RETURNING id`, typeID, "sw-"+tag)
	return r
}

func (r *sweepRig) exec(query string, args ...any) {
	r.t.Helper()
	if _, err := r.tx.Exec(query, args...); err != nil {
		r.t.Fatal(err)
	}
}

func (r *sweepRig) id(query string, args ...any) uuid.UUID {
	r.t.Helper()
	var id uuid.UUID
	if err := r.tx.QueryRow(query, args...).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

// An upload's row, requested that long ago, and its object in the store the row names
func (r *sweepRig) upload(dir, name string, in Visibility, status AssetStatus, age time.Duration) Asset {
	r.t.Helper()
	a := Asset{ID: uuid.Must(uuid.NewV7()), DirectoryPrefix: dir, Filename: name, MimeType: "image/jpeg", Visibility: in, Status: status}
	a.ObjectKey = dir + "/" + a.ID.String() + "-" + name
	r.exec(`INSERT INTO media_assets (id, directory_prefix, filename, object_key, mime_type, size_bytes, status, visibility, created_at)
		VALUES ($1, $2, $3, $4, $5, 10, $6, $7, now() - make_interval(secs => $8))`,
		a.ID, a.DirectoryPrefix, a.Filename, a.ObjectKey, a.MimeType, string(a.Status), string(a.Visibility), age.Seconds())
	r.storeOf(in).objects[a.ObjectKey] = true
	return a
}

func (r *sweepRig) storeOf(in Visibility) *memStore {
	if in == Private {
		return r.vault
	}
	return r.open
}

func (r *sweepRig) rowExists(a Asset) bool {
	r.t.Helper()
	var n int
	if err := r.tx.QueryRow(`SELECT count(*) FROM media_assets WHERE id = $1`, a.ID).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n == 1
}

func (r *sweepRig) gone(a Asset) bool {
	return !r.rowExists(a) && !r.open.objects[a.ObjectKey] && !r.vault.objects[a.ObjectKey]
}

func (r *sweepRig) kept(a Asset) bool {
	return r.rowExists(a) && r.storeOf(a.Visibility).objects[a.ObjectKey]
}

func (r *sweepRig) review(status string, files ...Asset) {
	r.t.Helper()
	ch := r.id(`SELECT id FROM channels ORDER BY created_at LIMIT 1`)
	id := r.id(`INSERT INTO reviews (product_id, guest_name, channel_id, locale, title, status) VALUES ($1, 'G', $2, 'en', 't', $3) RETURNING id`, r.product, ch, status)
	for _, f := range files {
		r.exec(`INSERT INTO review_media (review_id, asset_id) VALUES ($1, $2)`, id, f.ID)
	}
}

// Nothing removed a review upload: a photo staged or published for a review that was never sent stayed for good
func TestTheReviewUploadSweepRemovesWhatNoReviewTook(t *testing.T) {
	r := newSweepRig(t)
	folder := "reviews/" + r.product.String()

	staged := r.upload(folder, "staged.jpg", Private, AssetStatusPending, 2*day)
	published := r.upload(folder, "published.jpg", Public, AssetStatusReady, 2*day)
	resized := "derived/w640-webp/" + published.ObjectKey
	r.open.objects[resized] = true
	// A file being published when its process died: copied to the media store, under a row that still says private
	halfway := r.upload(folder, "halfway.jpg", Private, AssetStatusPending, 2*day)
	r.open.objects[halfway.ObjectKey] = true
	// A published file that had a second file sent to its signed URL
	resent := r.upload(folder, "resent.jpg", Public, AssetStatusReady, 2*day)
	r.vault.objects[resent.ObjectKey] = true

	onReview := r.upload(folder, "on-a-review.jpg", Public, AssetStatusReady, 30*day)
	onRejected := r.upload(folder, "on-a-rejected-review.jpg", Private, AssetStatusReady, 30*day)
	r.review("approved", onReview)
	r.review("rejected", onRejected)
	fresh := r.upload(folder, "an-hour-old.jpg", Private, AssetStatusPending, time.Hour)
	admin := r.id(`INSERT INTO admin_users (email, password_hash, first_name, last_name) VALUES ($1, 'x', 'A', 'B') RETURNING id`, "sw-"+uuid.NewString()[:8]+"@example.invalid")
	curated := r.upload(folder, "put-there-by-an-admin.jpg", Public, AssetStatusReady, 30*day)
	r.exec(`UPDATE media_assets SET created_by = $2 WHERE id = $1`, curated.ID, admin)
	elsewhere := r.upload("banners", "banner.jpg", Public, AssetStatusReady, 30*day)
	optionFile := r.upload("product-options/"+r.product.String(), "art.jpg", Private, AssetStatusPending, 2*day)

	n, err := r.svc.CleanupReviewUploads(r.ctx, day)
	if err != nil || n != 4 {
		t.Fatalf("swept %d (%v), want the four uploads no review took", n, err)
	}
	for name, a := range map[string]Asset{"staged and never sent": staged, "published and never taken": published, "caught halfway to the media store": halfway, "published, then sent to again": resent} {
		if !r.gone(a) {
			t.Errorf("an upload %s is still there: row %v, media store %v, private store %v", name, r.rowExists(a), r.open.objects[a.ObjectKey], r.vault.objects[a.ObjectKey])
		}
	}
	if r.open.objects[resized] {
		t.Error("a resized copy outlived the upload it was made from")
	}
	for name, a := range map[string]Asset{"on an approved review": onReview, "on a rejected review": onRejected, "an hour old": fresh, "put there by an admin": curated, "in another folder": elsewhere, "for a product option": optionFile} {
		if !r.kept(a) {
			t.Errorf("the sweep took a file %s", name)
		}
	}
}

// The option sweep took the first 500 a day, so a shop with more abandoned artwork than that never caught up - and the
// review sweep must not have the same ceiling
func TestTheUploadSweepsDrainPastOneBatch(t *testing.T) {
	r := newSweepRig(t)
	seed := func(dir string, count int) {
		r.exec(`INSERT INTO media_assets (id, directory_prefix, filename, object_key, mime_type, size_bytes, status, visibility, created_at)
			SELECT uuidv7(), $1, 'f.pdf', $1 || '/' || g || '.pdf', 'application/pdf', 10, 'pending', 'private', now() - interval '30 days'
			FROM generate_series(1, $2::int) g`, dir, count)
	}
	left := func(dir string) (n int) {
		if err := r.tx.QueryRow(`SELECT count(*) FROM media_assets WHERE directory_prefix = $1`, dir).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	options, reviews := "product-options/"+r.product.String(), "reviews/"+r.product.String()
	seed(options, 501)
	seed(reviews, sweepBatch+1)

	if n, err := r.svc.CleanupProductOptionUploads(r.ctx, 7*day, 500); err != nil || n != 501 || left(options) != 0 {
		t.Errorf("the option sweep took %d (%v) and left %d, want all 501 gone in one run", n, err, left(options))
	}
	if n, err := r.svc.CleanupReviewUploads(r.ctx, day); err != nil || n != sweepBatch+1 || left(reviews) != 0 {
		t.Errorf("the review sweep took %d (%v) and left %d, want all %d gone in one run", n, err, left(reviews), sweepBatch+1)
	}
}

// What the sweeps must never take: a file an order's line still points at
func TestTheOptionSweepKeepsAFileAnOrderLineRefersTo(t *testing.T) {
	r := newSweepRig(t)
	folder := "product-options/" + r.product.String()
	ordered := r.upload(folder, "ordered.jpg", Public, AssetStatusReady, 30*day)
	abandoned := r.upload(folder, "abandoned.jpg", Public, AssetStatusReady, 30*day)
	staged := r.upload(folder, "never-added.jpg", Private, AssetStatusPending, 30*day)
	recent := r.upload(folder, "last-week.jpg", Private, AssetStatusPending, 3*day)

	ch := r.id(`SELECT id FROM channels ORDER BY created_at LIMIT 1`)
	order := r.id(`INSERT INTO orders (channel_id, currency_code, status) VALUES ($1, 'USD', 'fulfilled') RETURNING id`, ch)
	line := r.id(`INSERT INTO order_lines (order_id, product_name, product_sku, unit_price, quantity, total_price) VALUES ($1, 'p', 'sw', 100, 1, 100) RETURNING id`, order)
	r.exec(`INSERT INTO order_line_options (order_line_id, product_option_id, input_type, file_url) VALUES ($1, $2, 'file', $3)`, line, uuid.New(), "https://cdn.test/"+ordered.ObjectKey)

	n, err := r.svc.CleanupProductOptionUploads(r.ctx, 7*day, 500)
	if err != nil || n != 2 {
		t.Fatalf("swept %d (%v), want the two that no line refers to", n, err)
	}
	if !r.kept(ordered) {
		t.Error("the sweep took the file an order line points at")
	}
	if !r.gone(abandoned) || !r.gone(staged) {
		t.Error("an option upload no line refers to is still there after a week")
	}
	if !r.kept(recent) {
		t.Error("the sweep took an option upload inside its week")
	}
}

// A signed upload URL outlives the upload: a second file sent to it lands in the private store after the first was
// published, under a key no private row names. Nothing reads it, and until this nothing removed it
func TestTheStagedObjectSweepRemovesWhatNoRowNames(t *testing.T) {
	r := newSweepRig(t)
	reviews, options := "reviews/"+r.product.String(), "product-options/"+r.product.String()
	old, recent := time.Now().Add(-2*day), time.Now().Add(-time.Hour)
	leave := func(key string, at time.Time) string {
		r.vault.objects[key] = true
		r.vault.modified[key] = at
		return key
	}

	published := r.upload(reviews, "published.jpg", Public, AssetStatusReady, 3*day)
	resent := leave(published.ObjectKey, old)
	untracked := leave(options+"/no-row-at-all.pdf", old)
	nested := leave(reviews+"/2026/12/no-row-either.jpg", old)

	staged := r.upload(reviews, "still-staged.jpg", Private, AssetStatusPending, 2*day)
	leave(staged.ObjectKey, old)
	rejected := r.upload(reviews, "rejected.jpg", Private, AssetStatusReady, 30*day)
	leave(rejected.ObjectKey, old)
	r.review("rejected", rejected)
	justSent := leave(reviews+"/sent-a-moment-ago.jpg", recent)
	undated := leave(reviews+"/no-date.jpg", time.Time{})
	notAnUpload := []string{leave("data/exports/j1/customers.csv", old), leave("webforms/f1/cv/u-cv.pdf", old), leave("contracts/deed.pdf", old)}

	n, err := r.svc.CleanupStagedObjects(r.ctx, day)
	if err != nil || n != 3 {
		t.Fatalf("swept %d (%v), want the three objects no private row names", n, err)
	}
	for _, key := range []string{resent, untracked, nested} {
		if r.vault.objects[key] {
			t.Errorf("an object no row names is still in the private store: %s", key)
		}
	}
	if !r.open.objects[published.ObjectKey] || !r.rowExists(published) {
		t.Error("the published file went with the second one sent to its URL")
	}
	for _, key := range append([]string{staged.ObjectKey, rejected.ObjectKey, justSent, undated}, notAnUpload...) {
		if !r.vault.objects[key] {
			t.Errorf("the sweep took %s", key)
		}
	}

	// With no private store an upload is signed for the key it is served from, and there is nothing to walk
	alone := NewService(NewRepository(db.New(r.tx)), r.open, "")
	if n, err := alone.CleanupStagedObjects(r.ctx, day); err != nil || n != 0 {
		t.Errorf("with no private store: swept %d (%v), want nothing", n, err)
	}
}
