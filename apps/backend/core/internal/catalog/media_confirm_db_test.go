package catalog

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/objstore"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// A store that holds what a browser put at a signed URL
type heldObjects struct {
	objstore.Storage
	mu         sync.Mutex
	bodies     map[string][]byte
	failDelete bool
}

func (*heldObjects) MaxUploadBytes() int64       { return 1 << 20 }
func (*heldObjects) PublicURL(key string) string { return "https://cdn.test/" + key }
func (*heldObjects) PresignUpload(_ context.Context, key, _ string, _ int64, _ time.Duration) (string, error) {
	return "https://upload.test/" + key, nil
}
func (h *heldObjects) put(key string, body []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.bodies[key] = body
}
func (h *heldObjects) has(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ok := h.bodies[key]
	return ok
}
func (h *heldObjects) Head(_ context.Context, key string) (int64, string, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	body, ok := h.bodies[key]
	return int64(len(body)), "", ok, nil
}
func (h *heldObjects) GetStream(_ context.Context, key string) (io.ReadCloser, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	body, ok := h.bodies[key]
	if !ok {
		return nil, objstore.ErrObjectNotFound
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}
func (h *heldObjects) Delete(_ context.Context, key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failDelete {
		return errors.New("store down")
	}
	delete(h.bodies, key)
	return nil
}

type confirmRig struct {
	t                             *testing.T
	ctx                           context.Context
	svc                           *Service
	store                         *heldObjects
	product, category, collection uuid.UUID
}

func newConfirmRig(t *testing.T) *confirmRig {
	t.Helper()
	conn := testdb.Require(t)
	repo := NewRepository(db.New(conn), nil)
	r := &confirmRig{t: t, ctx: context.Background(), store: &heldObjects{bodies: map[string][]byte{}}}
	r.svc = NewService(Deps{Repo: repo, Media: r.store})
	suffix := uuid.NewString()[:8]

	var typeID uuid.UUID
	mustScan(t, conn, &typeID, `INSERT INTO catalog_product_types (slug, name) VALUES ($1, 'confirm') RETURNING id`, "confirm-"+suffix)
	mustScan(t, conn, &r.product, `INSERT INTO catalog_products (product_type_id, sku, url, kind) VALUES ($1, $2, $2, 'simple') RETURNING id`, typeID, "confirm-"+suffix)
	category, err := repo.CreateCategory(r.ctx, CreateCategoryInput{Slug: "confirm-cat-" + suffix})
	if err != nil {
		t.Fatal(err)
	}
	collection, err := repo.CreateCollection(r.ctx, CreateCollectionInput{Slug: "confirm-col-" + suffix})
	if err != nil {
		t.Fatal(err)
	}
	r.category, r.collection = category.ID, collection.ID
	t.Cleanup(func() {
		_, _ = conn.Exec(`DELETE FROM catalog_products WHERE id = $1`, r.product)
		_, _ = conn.Exec(`DELETE FROM catalog_product_types WHERE id = $1`, typeID)
		_, _ = conn.Exec(`DELETE FROM catalog_categories WHERE id = $1`, r.category)
		_, _ = conn.Exec(`DELETE FROM catalog_collections WHERE id = $1`, r.collection)
	})
	return r
}

// A product picture that was asked for as mime, with body put at its signed URL
func (r *confirmRig) picture(mime string, body []byte) ProductMedia {
	r.t.Helper()
	m, err := r.svc.RequestMediaUpload(r.ctx, RequestMediaUploadInput{ProductID: r.product, Filename: "front", MimeType: mime, SizeBytes: 10})
	if err != nil {
		r.t.Fatal(err)
	}
	r.store.put(m.Media.S3Key, body)
	return m.Media
}

func (r *confirmRig) categoryCover(mime string, body []byte) string {
	r.t.Helper()
	c, err := r.svc.RequestCategoryCoverUpload(r.ctx, RequestCategoryCoverInput{CategoryID: r.category, Filename: "hero", MimeType: mime, SizeBytes: 10})
	if err != nil {
		r.t.Fatal(err)
	}
	r.store.put(c.Category.CoverImage.S3Key, body)
	return c.Category.CoverImage.S3Key
}

func (r *confirmRig) collectionCover(mime string, body []byte) string {
	r.t.Helper()
	c, err := r.svc.RequestCollectionCoverUpload(r.ctx, RequestCollectionCoverInput{CollectionID: r.collection, Filename: "hero", MimeType: mime, SizeBytes: 10})
	if err != nil {
		r.t.Fatal(err)
	}
	r.store.put(c.Collection.CoverImage.S3Key, body)
	return c.Collection.CoverImage.S3Key
}

func mismatch(err error) bool {
	return errors.Is(err, ErrTypeMismatch) && apperr.CodeOf(err) == "MEDIA_TYPE_MISMATCH"
}

var aPage = []byte("<!DOCTYPE html><script>alert(document.domain)</script>")

// A product picture's confirm checked that something had arrived and took the client's word for what and how big
func TestAConfirmedProductPictureIsCheckedAgainstItsBytes(t *testing.T) {
	r := newConfirmRig(t)

	m := r.picture("image/jpeg", aPage)
	if _, err := r.svc.ConfirmMediaUpload(r.ctx, ConfirmMediaUploadInput{MediaID: m.ID, Width: 800, Height: 600}); !mismatch(err) {
		t.Errorf("a page confirmed as a JPEG: %v, want MEDIA_TYPE_MISMATCH", err)
	}
	if r.store.has(m.S3Key) {
		t.Error("the page was left in the store")
	}
	if _, err := r.svc.GetProductMedia(r.ctx, m.ID); !errors.Is(err, ErrMediaNotFound) {
		t.Errorf("the refused picture's row: %v, want it gone", err)
	}

	m = r.picture("image/jpeg", mediatest.JPEGOriented(40, 30, 6))
	got, err := r.svc.ConfirmMediaUpload(r.ctx, ConfirmMediaUploadInput{MediaID: m.ID, Width: 9999, Height: 1})
	if err != nil || got.Status != MediaStatusReady || got.Width != 30 || got.Height != 40 {
		t.Errorf("a phone's portrait: %v, %s at %dx%d, want ready at 30x40", err, got.Status, got.Width, got.Height)
	}

	// The size no longer has to be sent for a picture that can be measured, and still does for one that can't
	m = r.picture("image/png", mediatest.PNG(40, 30))
	if got, err := r.svc.ConfirmMediaUpload(r.ctx, ConfirmMediaUploadInput{MediaID: m.ID}); err != nil || got.Width != 40 || got.Height != 30 {
		t.Errorf("a PNG confirmed with no size: %v, %dx%d, want 40x30", err, got.Width, got.Height)
	}
	m = r.picture("image/heic", mediatest.HEIC())
	if _, err := r.svc.ConfirmMediaUpload(r.ctx, ConfirmMediaUploadInput{MediaID: m.ID}); !errors.Is(err, ErrInvalidDimensions) {
		t.Errorf("a HEIC confirmed with no size: %v, want ErrInvalidDimensions", err)
	}
	if got, err := r.svc.ConfirmMediaUpload(r.ctx, ConfirmMediaUploadInput{MediaID: m.ID, Width: 3024, Height: 4032}); err != nil || got.Width != 3024 || got.Height != 4032 {
		t.Errorf("a HEIC: %v, %dx%d, want the client's 3024x4032", err, got.Width, got.Height)
	}

	// The row is the only record of where the file is, so it stays while the store still holds it
	m = r.picture("image/png", aPage)
	r.store.failDelete = true
	if _, err := r.svc.ConfirmMediaUpload(r.ctx, ConfirmMediaUploadInput{MediaID: m.ID, Width: 1, Height: 1}); !mismatch(err) {
		t.Errorf("a page the store won't delete: %v, want MEDIA_TYPE_MISMATCH", err)
	}
	if left, err := r.svc.GetProductMedia(r.ctx, m.ID); err != nil || left.Status != MediaStatusPending {
		t.Errorf("its row: %v, %s - want it kept, pending", err, left.Status)
	}
}

func TestAConfirmedCoverIsCheckedAgainstItsBytes(t *testing.T) {
	r := newConfirmRig(t)

	key := r.categoryCover("image/png", aPage)
	if _, err := r.svc.ConfirmCategoryCover(r.ctx, r.category, 800, 600); !mismatch(err) {
		t.Errorf("a page confirmed as a category's cover: %v, want MEDIA_TYPE_MISMATCH", err)
	}
	if r.store.has(key) {
		t.Error("the page was left in the store")
	}
	if c, err := r.svc.GetCategory(r.ctx, r.category, ""); err != nil || c.CoverImage != nil {
		t.Errorf("the category after its cover was refused: %v, cover %+v - want none", err, c.CoverImage)
	}
	r.categoryCover("image/png", mediatest.PNG(40, 30))
	if c, err := r.svc.ConfirmCategoryCover(r.ctx, r.category, 9999, 1); err != nil || c.CoverImage == nil || c.CoverImage.Status != "ready" || c.CoverImage.Width != 40 || c.CoverImage.Height != 30 {
		t.Errorf("a real cover: %v, %+v - want ready at 40x30", err, c.CoverImage)
	}

	key = r.collectionCover("image/webp", aPage)
	if _, err := r.svc.ConfirmCollectionCover(r.ctx, r.collection, 800, 600); !mismatch(err) {
		t.Errorf("a page confirmed as a collection's cover: %v, want MEDIA_TYPE_MISMATCH", err)
	}
	if r.store.has(key) {
		t.Error("the page was left in the store")
	}
	if c, err := r.svc.GetCollection(r.ctx, r.collection, ""); err != nil || c.CoverImage != nil {
		t.Errorf("the collection after its cover was refused: %v, cover %+v - want none", err, c.CoverImage)
	}
	r.collectionCover("image/webp", mediatest.WebP(1200, 400))
	if c, err := r.svc.ConfirmCollectionCover(r.ctx, r.collection, 0, 0); err != nil || c.CoverImage == nil || c.CoverImage.Status != "ready" || c.CoverImage.Width != 1200 || c.CoverImage.Height != 400 {
		t.Errorf("a real cover: %v, %+v - want ready at 1200x400", err, c.CoverImage)
	}

	// A cover the store won't let go keeps its row, and a cover asked for since is not the one a late refusal clears
	key = r.categoryCover("image/png", aPage)
	r.store.failDelete = true
	if _, err := r.svc.ConfirmCategoryCover(r.ctx, r.category, 1, 1); !mismatch(err) {
		t.Errorf("a page the store won't delete: %v, want MEDIA_TYPE_MISMATCH", err)
	}
	if c, err := r.svc.GetCategory(r.ctx, r.category, ""); err != nil || c.CoverImage == nil || c.CoverImage.S3Key != key {
		t.Errorf("its cover row: %v, %+v - want it kept", err, c.CoverImage)
	}
}
