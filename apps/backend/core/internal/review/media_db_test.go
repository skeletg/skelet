package review

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// The media library as a review sees it, with nothing behind it: it records what it was asked to accept, and refuses what a
// test tells it to
type stubMedia struct {
	t        *testing.T
	conn     *sql.DB
	accepted []uuid.UUID
	refuse   map[uuid.UUID]error
	// Set where the submission has to be refused before any file is looked at
	untouched bool
	// The moves it was asked for, and the ones it is to fail
	placed  []string
	stuck   map[uuid.UUID]bool
	noVault bool
}

// Moves a file as the library would, which to the database is a change of the row's visibility - and with no private
// store, as the library does then, changes nothing
func (m *stubMedia) Place(_ context.Context, assetID uuid.UUID, private bool) error {
	to := "public"
	if private {
		to = "private"
	}
	m.placed = append(m.placed, assetID.String()+" "+to)
	if m.stuck[assetID] {
		return errors.New("storage down")
	}
	if m.noVault {
		return nil
	}
	_, err := m.conn.Exec(`UPDATE media_assets SET visibility = $2 WHERE id = $1`, assetID, to)
	return err
}

func (m *stubMedia) Accept(_ context.Context, _, assetID uuid.UUID) error {
	if m.untouched {
		m.t.Errorf("file %s was looked up by a submission that should have been refused first", assetID)
	}
	if err := m.refuse[assetID]; err != nil {
		return err
	}
	m.accepted = append(m.accepted, assetID)
	return nil
}

// A product, a customer who bought it, and a media seam
type mediaFixture struct {
	reviewFixture
	ch, typeID, product uuid.UUID
	sku                 string
	media               *stubMedia
}

func newMediaFixture(t *testing.T) *mediaFixture {
	f := newReviewFixture(t)
	m := &mediaFixture{reviewFixture: f, ch: f.channel(), typeID: f.productType(), media: &stubMedia{t: t, conn: f.conn}}
	m.product, m.sku = f.product(m.typeID)
	f.svc.SetMediaFiles(m.media)
	return m
}

// A customer of the channel with a fulfilled order for the product, so the strict default policy lets them review it
func (m *mediaFixture) buyer(sku string) uuid.UUID {
	customer := m.customer(m.ch)
	order := m.id(`INSERT INTO orders (channel_id, currency_code, customer_id, status) VALUES ($1, 'USD', $2, 'fulfilled') RETURNING id`, m.ch, customer)
	m.exec(`INSERT INTO order_lines (order_id, product_name, product_sku, unit_price, quantity, total_price) VALUES ($1, 'p', $2, 100, 1, 100)`, order, sku)
	return customer
}

// An uploaded file's row, as the library would have made it for a review of the product
func (m *mediaFixture) file(product uuid.UUID) uuid.UUID {
	id := uuid.Must(uuid.NewV7())
	m.exec(`INSERT INTO media_assets (id, directory_prefix, filename, object_key, mime_type, size_bytes, status) VALUES ($1, $2, 'photo.jpg', $3, 'image/jpeg', 100, 'pending')`,
		id, "reviews/"+product.String(), "reviews/"+product.String()+"/"+id.String()+".jpg")
	return id
}

func (m *mediaFixture) files(n int) []uuid.UUID {
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i] = m.file(m.product)
	}
	return out
}

func (m *mediaFixture) submit(customer uuid.UUID, product uuid.UUID, files ...uuid.UUID) (Review, error) {
	return m.svc.SubmitReview(on(m.ch), m.typeID, SubmitReviewInput{ProductID: product, CustomerID: &customer, ChannelID: m.ch, Locale: "en", Title: "t", MediaAssetIDs: files})
}

// The files a review holds, in the order it shows them
func (m *mediaFixture) attached(reviewID uuid.UUID) []uuid.UUID {
	m.t.Helper()
	rows, err := m.conn.Query(`SELECT asset_id FROM review_media WHERE review_id = $1 ORDER BY sort_order`, reviewID)
	if err != nil {
		m.t.Fatal(err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			m.t.Fatal(err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		m.t.Fatal(err)
	}
	return out
}

func (m *mediaFixture) reviewsBy(customer uuid.UUID) int {
	m.t.Helper()
	var n int
	if err := m.conn.QueryRow(`SELECT count(*) FROM reviews WHERE customer_id = $1`, customer).Scan(&n); err != nil {
		m.t.Fatal(err)
	}
	return n
}

// A submission's list of files had no end: each id cost a database read and, for a file not yet confirmed, a read of the
// store, and one request could carry two hundred thousand of them
func TestAReviewNamesAtMostTenFiles(t *testing.T) {
	m := newMediaFixture(t)
	customer := m.buyer(m.sku)

	m.media.untouched = true
	eleven := make([]uuid.UUID, MaxMediaFiles+1)
	for i := range eleven {
		eleven[i] = uuid.New() // ids of nothing: the refusal comes before anyone finds that out
	}
	_, err := m.submit(customer, m.product, eleven...)
	if !errors.Is(err, ErrTooManyFiles) || apperr.CodeOf(err) != "REVIEW_TOO_MANY_FILES" {
		t.Fatalf("eleven files: %v (%s), want REVIEW_TOO_MANY_FILES", err, apperr.CodeOf(err))
	}
	if n := m.reviewsBy(customer); n != 0 {
		t.Fatalf("the refused submission left %d reviews", n)
	}
	m.media.untouched = false

	// Ten is the limit, not short of it - and the same file named again is the same file
	ten := m.files(MaxMediaFiles)
	named := slices.Concat(ten, ten[:4], ten[7:])
	rev, err := m.submit(customer, m.product, named...)
	if err != nil {
		t.Fatalf("ten files, some named twice: %v", err)
	}
	if !slices.Equal(m.media.accepted, ten) {
		t.Errorf("the library was asked for %d files, want each of the ten once, in the order named", len(m.media.accepted))
	}
	if got := m.attached(rev.ID); !slices.Equal(got, ten) {
		t.Errorf("the review holds %d files, want the ten in the order named", len(got))
	}
}

// The submission took any media id at all, so a review could carry a picture from someone else's review - or, before the
// library fenced it, any file in the shop's library
func TestAFileOnAnotherReviewIsNotYoursToName(t *testing.T) {
	m := newMediaFixture(t)
	other, otherSKU := m.reviewFixture.product(m.typeID)
	alice, bob := m.buyer(m.sku), m.buyer(m.sku)
	m.exec(`INSERT INTO order_lines (order_id, product_name, product_sku, unit_price, quantity, total_price) SELECT id, 'p', $2, 100, 1, 100 FROM orders WHERE customer_id = $1`, alice, otherSKU)

	hers := m.file(m.product)
	first, err := m.submit(alice, m.product, hers)
	if err != nil {
		t.Fatal(err)
	}
	guests := m.file(m.product)
	guestReview := m.id(`INSERT INTO reviews (product_id, guest_name, channel_id, locale, title, status) VALUES ($1, 'G', $2, 'en', 'g', 'approved') RETURNING id`, m.product, m.ch)
	m.exec(`INSERT INTO review_media (review_id, asset_id) VALUES ($1, $2)`, guestReview, guests)
	m.media.accepted = nil

	for name, tc := range map[string]struct {
		by      uuid.UUID
		product uuid.UUID
		file    uuid.UUID
	}{
		"another customer's": {bob, m.product, hers},
		"a guest's":          {bob, m.product, guests},
		"her own, from her review of another one": {alice, other, hers},
	} {
		before := m.reviewsBy(tc.by)
		_, err := m.submit(tc.by, tc.product, m.file(tc.product), tc.file)
		if !errors.Is(err, ErrMediaHeldElsewhere) || apperr.CodeOf(err) != "MEDIA_UPLOAD_INVALID" {
			t.Errorf("%s file: %v (%s), want MEDIA_UPLOAD_INVALID", name, err, apperr.CodeOf(err))
		}
		if after := m.reviewsBy(tc.by); after != before {
			t.Errorf("%s file: the refused submission left a review behind", name)
		}
	}
	if len(m.media.accepted) != 0 {
		t.Errorf("%d files were accepted by submissions that were refused for another one", len(m.media.accepted))
	}
	if got := m.attached(first.ID); !slices.Equal(got, []uuid.UUID{hers}) {
		t.Errorf("her review now holds %v, want her file untouched", got)
	}
}

// Rewriting a review names the files it keeps: the ones it already holds are its own
func TestARewrittenReviewKeepsItsOwnFiles(t *testing.T) {
	m := newMediaFixture(t)
	customer := m.buyer(m.sku)
	x, y, z := m.file(m.product), m.file(m.product), m.file(m.product)

	first, err := m.submit(customer, m.product, x, y)
	if err != nil {
		t.Fatal(err)
	}
	second, err := m.submit(customer, m.product, y, z)
	if err != nil {
		t.Fatalf("the rewrite, keeping one file and adding one: %v", err)
	}
	if second.ID != first.ID {
		t.Fatal("the rewrite made a second review")
	}
	if got := m.attached(second.ID); !slices.Equal(got, []uuid.UUID{y, z}) {
		t.Errorf("the rewritten review holds %v, want the kept file then the new one", got)
	}
}

// A submission refused for one file has already had the others accepted. The shopper takes the bad one out and sends the
// rest again - the same ids, published now, and still nobody's
func TestARetryAfterARefusalNamesTheSameFiles(t *testing.T) {
	m := newMediaFixture(t)
	customer := m.buyer(m.sku)
	good, bad := m.file(m.product), m.file(m.product)
	refusal := apperr.New("MEDIA_TYPE_MISMATCH", apperr.ClassValidation, "not a picture")
	m.media.refuse = map[uuid.UUID]error{bad: refusal}

	if _, err := m.submit(customer, m.product, good, bad); !errors.Is(err, refusal) {
		t.Fatalf("a refused file: %v, want the library's refusal as it is", err)
	}
	if n := m.reviewsBy(customer); n != 0 {
		t.Fatalf("the refused submission left %d reviews", n)
	}
	rev, err := m.submit(customer, m.product, good)
	if err != nil {
		t.Fatalf("the retry without the refused file: %v", err)
	}
	if got := m.attached(rev.ID); !slices.Equal(got, []uuid.UUID{good}) {
		t.Errorf("the review holds %v, want the file that was good all along", got)
	}
}

// Built without a library - the ops CLI - a service has nothing to read a file with, so it takes none
func TestAServiceWithNoLibraryTakesNoFiles(t *testing.T) {
	m := newMediaFixture(t)
	m.svc.SetMediaFiles(nil)
	customer := m.buyer(m.sku)
	if _, err := m.submit(customer, m.product, m.file(m.product)); err == nil {
		t.Fatal("a review with a file was saved by a service that cannot read files")
	}
	if _, err := m.submit(customer, m.product); err != nil {
		t.Fatalf("a review with no files: %v", err)
	}
}
