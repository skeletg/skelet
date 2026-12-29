package medialibrary

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// An upload that was asked for and has arrived: a pending row, and whatever the browser put at its key
func arrived(repo *memRepo, st *memStore, mime string, body []byte) Asset {
	a := Asset{ID: uuid.New(), DirectoryPrefix: "banners", Filename: "upload", ObjectKey: "banners/" + uuid.NewString(), MimeType: mime, Status: AssetStatusPending}
	repo.assets[a.ID] = a
	st.put(a.ObjectKey, body)
	return a
}

func size(w, h int32) (*int32, *int32) { return &w, &h }

// Confirming an upload checked that something had arrived and took the client's word for what. A page, a script or a
// drawing with a script in it, declared as a picture, was marked ready and served from the shop's media address
func TestAConfirmedUploadIsCheckedAgainstItsBytes(t *testing.T) {
	ctx := context.Background()
	wrong := mediatest.Impostors()
	wrong["a PNG"] = mediatest.PNG(8, 6)
	wrong["a film"] = mediatest.MP4()
	wrong["a page behind a JPEG's first bytes"] = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, "<script>alert(document.domain)</script>"...)
	for what, body := range wrong {
		svc, st, repo := fixture()
		a := arrived(repo, st, "image/jpeg", body)
		w, h := size(800, 600)
		_, err := svc.ConfirmUpload(ctx, ConfirmUploadInput{AssetID: a.ID, Width: w, Height: h})
		if !errors.Is(err, ErrTypeMismatch) || apperr.CodeOf(err) != "MEDIA_TYPE_MISMATCH" {
			t.Errorf("%s confirmed as a JPEG: %v (%s), want MEDIA_TYPE_MISMATCH", what, err, apperr.CodeOf(err))
		}
		if st.objects[a.ObjectKey] {
			t.Errorf("%s declared a JPEG was left in the store", what)
		}
		if _, there := repo.assets[a.ID]; there {
			t.Errorf("%s declared a JPEG kept its row", what)
		}
	}

	for mime, body := range mediatest.All() {
		svc, st, repo := fixture()
		a := arrived(repo, st, mime, body)
		w, h := size(8, 6)
		got, err := svc.ConfirmUpload(ctx, ConfirmUploadInput{AssetID: a.ID, Width: w, Height: h})
		if err != nil || got.Status != AssetStatusReady || !st.objects[a.ObjectKey] {
			t.Errorf("a real %s: %v, status %s, kept %v - want it ready", mime, err, got.Status, st.objects[a.ObjectKey])
		}
	}
}

func TestAConfirmedPicturesSizeIsReadFromTheFile(t *testing.T) {
	ctx := context.Background()
	for name, tc := range map[string]struct {
		mime string
		body []byte
		w, h int32
	}{
		"jpeg":               {"image/jpeg", mediatest.JPEG(40, 30), 40, 30},
		"a phone's portrait": {"image/jpeg", mediatest.JPEGOriented(40, 30, 6), 30, 40},
		"png":                {"image/png", mediatest.PNG(40, 30), 40, 30},
		"gif":                {"image/gif", mediatest.GIF(40, 30), 40, 30},
		"webp":               {"image/webp", mediatest.WebP(4000, 3000), 4000, 3000},
	} {
		svc, st, repo := fixture()
		a := arrived(repo, st, tc.mime, tc.body)
		w, h := size(9999, 1)
		got, err := svc.ConfirmUpload(ctx, ConfirmUploadInput{AssetID: a.ID, Width: w, Height: h})
		if err != nil || got.Width == nil || got.Height == nil || *got.Width != tc.w || *got.Height != tc.h {
			t.Errorf("%s: %v, recorded %s, want %dx%d", name, err, dims(got), tc.w, tc.h)
		}

		// The arguments stay, and for a picture that can be measured they no longer have to be sent
		svc, st, repo = fixture()
		a = arrived(repo, st, tc.mime, tc.body)
		got, err = svc.ConfirmUpload(ctx, ConfirmUploadInput{AssetID: a.ID})
		if err != nil || got.Width == nil || *got.Width != tc.w {
			t.Errorf("%s confirmed with no size sent: %v, recorded %s", name, err, dims(got))
		}
	}
}

func dims(a Asset) string {
	if a.Width == nil || a.Height == nil {
		return "no size"
	}
	return fmt.Sprintf("%dx%d", *a.Width, *a.Height)
}

// HEIC is taken because phones send it and nothing here can open it. Its size is the client's, as it always was
func TestAConfirmedHEICKeepsTheClientsSize(t *testing.T) {
	ctx := context.Background()
	for _, mime := range []string{"image/heic", "image/heif"} {
		svc, st, repo := fixture()
		a := arrived(repo, st, mime, mediatest.Of(mime))
		w, h := size(3024, 4032)
		got, err := svc.ConfirmUpload(ctx, ConfirmUploadInput{AssetID: a.ID, Width: w, Height: h})
		if err != nil || got.Width == nil || *got.Width != 3024 || *got.Height != 4032 {
			t.Errorf("%s: %v, recorded %s, want the client's 3024x4032", mime, err, dims(got))
		}

		svc, st, repo = fixture()
		a = arrived(repo, st, mime, mediatest.Of(mime))
		if _, err := svc.ConfirmUpload(ctx, ConfirmUploadInput{AssetID: a.ID}); !errors.Is(err, ErrInvalidDimensions) {
			t.Errorf("%s with no size sent: %v, want ErrInvalidDimensions", mime, err)
		}
		if !st.objects[a.ObjectKey] || repo.assets[a.ID].Status != AssetStatusPending {
			t.Errorf("%s with no size sent lost its file or its row: it can be confirmed again with one", mime)
		}
	}
	// A film and a document have no size to require
	for _, mime := range []string{"video/mp4", "application/pdf"} {
		svc, st, repo := fixture()
		a := arrived(repo, st, mime, mediatest.Of(mime))
		if got, err := svc.ConfirmUpload(ctx, ConfirmUploadInput{AssetID: a.ID}); err != nil || got.Width != nil {
			t.Errorf("%s: %v, size %s, want it ready with none", mime, err, dims(got))
		}
	}
}

// A file is deleted on what its bytes say, never on a store that couldn't be read
func TestAStoreThatCantBeReadIsNotAMismatch(t *testing.T) {
	svc, st, repo := fixture()
	a := arrived(repo, st, "image/jpeg", mediatest.JPEG(8, 6))
	st.failRead = errors.New("store down")
	_, err := svc.ConfirmUpload(context.Background(), ConfirmUploadInput{AssetID: a.ID})
	if err == nil || errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("confirm with the store down: %v, want the store's error", err)
	}
	if !st.objects[a.ObjectKey] || repo.assets[a.ID].Status != AssetStatusPending || len(st.deleted) != 0 {
		t.Error("a file that couldn't be read was deleted, or its row changed")
	}
}

// The row is the only record of where the file is, so it stays until the file is gone
func TestAMismatchedUploadTheStoreWontDeleteKeepsItsRow(t *testing.T) {
	svc, st, repo := fixture()
	a := arrived(repo, st, "image/png", []byte("<html>"))
	st.failDelete[a.ObjectKey] = true
	if _, err := svc.ConfirmUpload(context.Background(), ConfirmUploadInput{AssetID: a.ID}); !errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("confirm: %v, want ErrTypeMismatch", err)
	}
	if got, there := repo.assets[a.ID]; !there || got.Status != AssetStatusPending {
		t.Error("the row went, or was marked ready, while the store still holds the file")
	}
}
