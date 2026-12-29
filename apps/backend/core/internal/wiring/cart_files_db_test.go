package wiring

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
	"github.com/skeletg/skelet/apps/backend/core/internal/medialibrary"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/objstore"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// The media library over the real table and two real stores: a media directory that is served, and a private one that isn't
type stagingRig struct {
	t              *testing.T
	ctx            context.Context
	lib            *medialibrary.Service
	media, private objstore.Storage
}

func newStagingRig(t *testing.T) *stagingRig {
	t.Helper()
	conn := testdb.Require(t)
	t.Setenv("STORAGE_UPLOAD_URL", "http://shop.test")
	vault := filepath.Join(t.TempDir(), "vault")
	media, _ := privateRig(t, vault, nil)
	cfg, asked, err := objstore.PrivateConfigFromEnv(os.Getenv)
	if err != nil || !asked {
		t.Fatalf("private store config: %v (asked %v)", err, asked)
	}
	private, err := objstore.New(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	lib := medialibrary.NewService(medialibrary.NewRepository(db.New(conn)), media, "")
	lib.SetPrivateStore(private)
	if !lib.HasPrivate() {
		t.Fatal("the rig has no private half")
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(`DELETE FROM media_assets WHERE directory_prefix LIKE 'product-options/%' OR directory_prefix LIKE 'reviews/%'`)
	})
	return &stagingRig{t: t, ctx: context.Background(), lib: lib, media: media, private: private}
}

// An upload asked for under dir and sent: the bytes go where the URL was signed for, as a browser's PUT would put them
func (r *stagingRig) upload(dir, name, mime string, body []byte) medialibrary.Asset {
	r.t.Helper()
	res, err := r.lib.RequestStagedUpload(r.ctx, medialibrary.StagedUploadInput{Dir: dir, Filename: name, MimeType: mime, SizeBytes: int64(max(len(body), 1))})
	if err != nil {
		r.t.Fatalf("stage %s: %v", name, err)
	}
	if !strings.HasPrefix(res.UploadURL, "http://shop.test"+strings.TrimSuffix(objstore.PrivateUploadPath, "/")+"/") {
		r.t.Fatalf("the upload was signed for %s, want the private store's route", res.UploadURL)
	}
	if body != nil {
		if err := r.private.PutBytes(r.ctx, res.Asset.ObjectKey, body, mime); err != nil {
			r.t.Fatal(err)
		}
	}
	return res.Asset
}

func (r *stagingRig) served(key string) []byte {
	r.t.Helper()
	body, err := r.media.GetStream(r.ctx, key)
	if errors.Is(err, objstore.ErrObjectNotFound) {
		return nil
	}
	if err != nil {
		r.t.Fatal(err)
	}
	defer body.Close()
	b, _ := io.ReadAll(body)
	return b
}

// Every object in the media store - the one anyone can fetch from
func (r *stagingRig) published() []string {
	r.t.Helper()
	keys, err := r.media.ListPrefix(r.ctx, "")
	if err != nil {
		r.t.Fatal(err)
	}
	return keys
}

func optionsOf(product uuid.UUID) string { return "product-options/" + product.String() }

// A file option's upload was signed into the media store and attached unread. It is staged privately now, and the cart is
// where it is read and published
func TestTheCartPublishesAnOptionFileWhenItIsAdded(t *testing.T) {
	rig := newStagingRig(t)
	files := NewCartFileAdapter(rig.lib, rig.media)
	product := uuid.New()
	artwork := mediatest.PDF()

	a := rig.upload(optionsOf(product), "Artwork Final.PDF", "application/pdf", artwork)
	if rig.served(a.ObjectKey) != nil {
		t.Fatal("a staged option file is in the media store before any cart named it")
	}
	if keys := rig.published(); len(keys) != 0 {
		t.Fatalf("the media store holds %v before any cart named the file", keys)
	}

	got, err := files.ResolveFileAsset(rig.ctx, product, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Filename != "Artwork-Final.pdf" || got.MimeType != "application/pdf" || got.SizeBytes != int64(len(artwork)) {
		t.Errorf("resolved as %+v, want the stored name, the type, and the stored object's %d bytes", got, len(artwork))
	}
	if !strings.HasPrefix(got.URL, "http://shop.test/files/") || !strings.HasSuffix(got.URL, a.ObjectKey) {
		t.Errorf("the line would snapshot %q, want the media store's address of %s", got.URL, a.ObjectKey)
	}
	if !bytes.Equal(rig.served(a.ObjectKey), artwork) {
		t.Error("the media store does not hold the file the cart accepted")
	}
	if _, _, staged, _ := rig.private.Head(rig.ctx, a.ObjectKey); staged {
		t.Error("the private store still holds the file after it was published")
	}

	// The same upload going into a cart again - a second line, a retry, the quantity raised - is the same file
	again, err := files.ResolveFileAsset(rig.ctx, product, a.ID)
	if err != nil || again != got {
		t.Errorf("the same file added twice: %v, %+v then %+v", err, got, again)
	}
}

func TestTheCartsFileRefusalsCarryTheirOwnCodes(t *testing.T) {
	rig := newStagingRig(t)
	files := NewCartFileAdapter(rig.lib, rig.media)
	product, other := uuid.New(), uuid.New()

	for name, tc := range map[string]struct {
		asset medialibrary.Asset
		code  string
	}{
		"a page uploaded as a PDF":        {rig.upload(optionsOf(product), "terms.pdf", "application/pdf", []byte("<html><script>alert(1)</script>")), "MEDIA_TYPE_MISMATCH"},
		"a file that was never sent":      {rig.upload(optionsOf(product), "art.pdf", "application/pdf", nil), "MEDIA_UPLOAD_NOT_RECEIVED"},
		"another product's option file":   {rig.upload(optionsOf(other), "art.pdf", "application/pdf", mediatest.PDF()), "MEDIA_UPLOAD_INVALID"},
		"a review photo of this product":  {rig.upload("reviews/"+product.String(), "photo.jpg", "image/jpeg", mediatest.JPEG(8, 6)), "MEDIA_UPLOAD_INVALID"},
		"an id that names nothing at all": {medialibrary.Asset{ID: uuid.New()}, "MEDIA_UPLOAD_INVALID"},
	} {
		_, err := files.ResolveFileAsset(rig.ctx, product, tc.asset.ID)
		if apperr.CodeOf(err) != tc.code {
			t.Errorf("%s: %v (%s), want %s", name, err, apperr.CodeOf(err), tc.code)
		}
		if tc.asset.ObjectKey != "" && rig.served(tc.asset.ObjectKey) != nil {
			t.Errorf("%s reached the media store", name)
		}
	}
	if keys := rig.published(); len(keys) != 0 {
		t.Errorf("the media store holds %v after nothing but refusals", keys)
	}
}
