package wiring

import (
	"bytes"
	"context"
	"database/sql"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
	"github.com/skeletg/skelet/apps/backend/core/internal/review"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// The review service over the real media library: a product, and a customer who bought it
type reviewMediaRig struct {
	*stagingRig
	conn                              *sql.DB
	reviews                           *review.Service
	channelID, typeID, product, buyer uuid.UUID
}

func newReviewMediaRig(t *testing.T) *reviewMediaRig {
	t.Helper()
	rig := newStagingRig(t)
	conn := testdb.Require(t)
	tx := txrunner.New(conn)
	svc := review.NewService(review.NewRepository(db.New(conn), tx), tx)
	svc.SetMediaFiles(NewReviewMediaAdapter(rig.lib))
	r := &reviewMediaRig{stagingRig: rig, conn: conn, reviews: svc}

	tag := uuid.NewString()[:8]
	r.channelID = r.id(`INSERT INTO channels (slug, name, currency_code, is_active) VALUES ($1, 'R', 'USD', true) RETURNING id`, "rm-"+tag)
	r.typeID = r.id(`INSERT INTO catalog_product_types (slug, name) VALUES ($1, 'T') RETURNING id`, "rm-"+tag)
	r.product = r.id(`INSERT INTO catalog_products (product_type_id, sku, url, kind) VALUES ($1, $2, $2, 'simple') RETURNING id`, r.typeID, "rm-"+tag)
	group := r.id(`SELECT id FROM customer_groups LIMIT 1`)
	r.buyer = r.id(`INSERT INTO customers (email, password_hash, customer_group_id, channel_id) VALUES ($1, 'x', $2, $3) RETURNING id`, "rm-"+tag+"@example.invalid", group, r.channelID)
	order := r.id(`INSERT INTO orders (channel_id, currency_code, customer_id, status) VALUES ($1, 'USD', $2, 'fulfilled') RETURNING id`, r.channelID, r.buyer)
	if _, err := conn.Exec(`INSERT INTO order_lines (order_id, product_name, product_sku, unit_price, quantity, total_price) VALUES ($1, 'p', $2, 100, 1, 100)`, order, "rm-"+tag); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *reviewMediaRig) id(query string, args ...any) uuid.UUID {
	r.t.Helper()
	var id uuid.UUID
	if err := r.conn.QueryRow(query, args...).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *reviewMediaRig) submit(files ...uuid.UUID) (review.Review, error) {
	ctx := channel.WithChannel(context.Background(), &channel.Channel{ID: r.channelID, DefaultLocale: "en"})
	return r.reviews.SubmitReview(ctx, r.typeID, review.SubmitReviewInput{
		ProductID: r.product, CustomerID: &r.buyer, ChannelID: r.channelID, Locale: "en", Title: "t", MediaAssetIDs: files,
	})
}

func (r *reviewMediaRig) reviewCount() int {
	r.t.Helper()
	var n int
	if err := r.conn.QueryRow(`SELECT count(*) FROM reviews WHERE product_id = $1`, r.product).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n
}

func reviewsOf(product uuid.UUID) string { return "reviews/" + product.String() }

// A review photo was signed into the media store and attached without being read: it was public before any review named it,
// it stayed 'pending' for good because the confirm it was given always failed, and its size was never known
func TestAReviewsFilesArePublishedBeforeTheyAreAttached(t *testing.T) {
	r := newReviewMediaRig(t)
	photo, clip := mediatest.JPEG(8, 6), mediatest.MP4()

	a := r.upload(reviewsOf(r.product), "front.jpg", "image/jpeg", photo)
	b := r.upload(reviewsOf(r.product), "unboxing.mp4", "video/mp4", clip)
	if keys := r.published(); len(keys) != 0 {
		t.Fatalf("the media store holds %v before any review named the files", keys)
	}

	rev, err := r.submit(a.ID, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(r.served(a.ObjectKey), photo) || !bytes.Equal(r.served(b.ObjectKey), clip) {
		t.Error("the media store does not hold the files the review was submitted with")
	}
	var status, visibility string
	var width, height sql.NullInt32
	if err := r.conn.QueryRow(`SELECT status, visibility, width, height FROM media_assets WHERE id = $1`, a.ID).Scan(&status, &visibility, &width, &height); err != nil {
		t.Fatal(err)
	}
	if status != "ready" || visibility != "public" || width.Int32 != 8 || height.Int32 != 6 {
		t.Errorf("the photo's row is %s/%s at %dx%d, want ready and public at the 8x6 the file is", status, visibility, width.Int32, height.Int32)
	}
	full, err := r.reviews.GetReviewWithDetails(r.ctx, rev.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Media) != 2 || full.Media[0].AssetID != a.ID || full.Media[1].AssetID != b.ID || full.Media[0].Width == nil || *full.Media[0].Width != 8 {
		t.Errorf("the review reads back with %+v, want the photo at its size, then the clip", full.Media)
	}

	// Rewriting the review with the photo it holds keeps it, and nothing has to be uploaded again
	if _, err := r.submit(a.ID); err != nil {
		t.Errorf("the rewrite, keeping the photo: %v", err)
	}
}

func TestAReviewIsNotSavedWithAFileThatIsRefused(t *testing.T) {
	r := newReviewMediaRig(t)
	other := uuid.New()
	good := r.upload(reviewsOf(r.product), "front.jpg", "image/jpeg", mediatest.JPEG(8, 6))

	for name, tc := range map[string]struct {
		file uuid.UUID
		code string
	}{
		"a page uploaded as a picture":   {r.upload(reviewsOf(r.product), "x.jpg", "image/jpeg", []byte("<html><script>alert(1)</script>")).ID, "MEDIA_TYPE_MISMATCH"},
		"a file that was never sent":     {r.upload(reviewsOf(r.product), "y.jpg", "image/jpeg", nil).ID, "MEDIA_UPLOAD_NOT_RECEIVED"},
		"another product's review photo": {r.upload(reviewsOf(other), "z.jpg", "image/jpeg", mediatest.JPEG(8, 6)).ID, "MEDIA_UPLOAD_INVALID"},
		"this product's option file":     {r.upload(optionsOf(r.product), "art.pdf", "application/pdf", mediatest.PDF()).ID, "MEDIA_UPLOAD_INVALID"},
		"an id that names nothing":       {uuid.New(), "MEDIA_UPLOAD_INVALID"},
	} {
		if _, err := r.submit(good.ID, tc.file); apperr.CodeOf(err) != tc.code {
			t.Errorf("%s: %v (%s), want %s", name, err, apperr.CodeOf(err), tc.code)
		}
	}
	if n := r.reviewCount(); n != 0 {
		t.Fatalf("%d reviews were saved by submissions that were refused", n)
	}
	// What was good was accepted on the way, and is the only thing that reached the media store
	if keys := r.published(); len(keys) != 1 || keys[0] != good.ObjectKey {
		t.Errorf("the media store holds %v, want the one file that passed", keys)
	}
	// The shopper sends the review again with the file that was fine
	if _, err := r.submit(good.ID); err != nil {
		t.Errorf("the retry with the good file alone: %v", err)
	}
}
