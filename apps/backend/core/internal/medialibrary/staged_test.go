package medialibrary

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/media"
	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

const reviewsOf = "reviews/0198f3a0-0000-7000-8000-000000000001"

// A shopper's upload: asked for, then PUT to the signed URL - which is to say, into whichever store it was signed for
func staged(t *testing.T, svc *Service, into *memStore, mime string, body []byte) Asset {
	t.Helper()
	res, err := svc.RequestStagedUpload(context.Background(), StagedUploadInput{Dir: reviewsOf, Filename: "photo.upload", MimeType: mime, SizeBytes: int64(len(body)) + 1})
	if err != nil {
		t.Fatalf("stage %s: %v", mime, err)
	}
	if body != nil {
		into.put(res.Asset.ObjectKey, body)
	}
	return res.Asset
}

func held(st *memStore, key string) []byte {
	if !st.objects[key] {
		return nil
	}
	return st.bodies[key]
}

// A review photo was signed straight into the media store: at a public address from the moment the PUT landed, whether or
// not a review was ever submitted, and whatever the bytes were
func TestAShoppersUploadIsStagedPrivatelyAndPublishedWhenAccepted(t *testing.T) {
	ctx := context.Background()
	svc, open, vault, repo := twoHalves()
	photo := mediatest.JPEGOriented(40, 30, 6)

	res, err := svc.RequestStagedUpload(ctx, StagedUploadInput{Dir: reviewsOf, Filename: "My Photo.JPG", MimeType: "image/jpeg", SizeBytes: 100})
	if err != nil {
		t.Fatal(err)
	}
	a := res.Asset
	if a.Visibility != Private || a.Status != AssetStatusPending || a.URL != "" || res.UploadURL == "" {
		t.Fatalf("staged as %s/%s with address %q - want private, pending, none", a.Visibility, a.Status, a.URL)
	}
	if len(vault.signed) != 1 || vault.signed[0] != a.ObjectKey || len(open.signed) != 0 {
		t.Fatalf("signed into the media store %v, the private one %v - want only the private one", open.signed, vault.signed)
	}
	if a.CreatedBy != nil {
		t.Error("a shopper's upload was recorded as an admin's")
	}
	vault.put(a.ObjectKey, photo)
	if open.objects[a.ObjectKey] {
		t.Fatal("a staged file is in the media store")
	}
	if _, err := svc.GetAsset(ctx, a.ID); !errors.Is(err, ErrAssetNotFound) {
		t.Errorf("a staged file read as a public one: %v", err)
	}

	got, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf})
	if err != nil {
		t.Fatal(err)
	}
	if got.WasPublished {
		t.Error("a file accepted for the first time was reported as published before")
	}
	pub := got.Asset
	if pub.Visibility != Public || pub.Status != AssetStatusReady || pub.ObjectKey != a.ObjectKey || pub.URL != "https://cdn.test/"+a.ObjectKey {
		t.Errorf("accepted as %s/%s at %q (%s) - want public, ready, the same key, an address", pub.Visibility, pub.Status, pub.ObjectKey, pub.URL)
	}
	if pub.Width == nil || *pub.Width != 30 || *pub.Height != 40 {
		t.Errorf("recorded %s, want the 30x40 the file is shown at", dims(pub))
	}
	if !bytes.Equal(held(open, a.ObjectKey), photo) {
		t.Error("the media store does not hold the bytes that were uploaded")
	}
	if vault.objects[a.ObjectKey] {
		t.Error("the private store still holds the file after it was published")
	}
	if row := repo.assets[a.ID]; row.Visibility != Public || row.Status != AssetStatusReady {
		t.Errorf("the row is %s/%s", row.Visibility, row.Status)
	}

	// Named again - a retry, or a resubmitted review - it is what it already is, and the caller is told so
	again, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf})
	if err != nil || !again.WasPublished || again.Asset.URL == "" {
		t.Errorf("accepting a published file again: %v, published before = %v", err, again.WasPublished)
	}
}

func TestEachSurfaceStagesItsOwnTypes(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := twoHalves()
	for name, tc := range map[string]struct {
		types []string
		mime  string
		ok    bool
	}{
		"a review photo":                  {media.ReviewMediaTypes, "image/heic", true},
		"a review film":                   {media.ReviewMediaTypes, "video/quicktime", true},
		"a PDF as review media":           {media.ReviewMediaTypes, "application/pdf", false},
		"a PDF where nothing is narrowed": {nil, "application/pdf", true},
		"a page, anywhere":                {nil, "text/html", false},
		"a type the surface names but the library never took": {[]string{"text/html"}, "text/html", false},
	} {
		_, err := svc.RequestStagedUpload(ctx, StagedUploadInput{Dir: reviewsOf, Filename: "file.upload", MimeType: tc.mime, SizeBytes: 10, Types: tc.types})
		if tc.ok && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !tc.ok && (!errors.Is(err, ErrInvalidMimeType) || apperr.CodeOf(err) != "MEDIA_INVALID_MIME_TYPE") {
			t.Errorf("%s: %v, want MEDIA_INVALID_MIME_TYPE", name, err)
		}
	}
}

func refusedAs(err error, sentinel error, code string) bool {
	return errors.Is(err, sentinel) && apperr.CodeOf(err) == code
}

// The review path took any public file's id; the cart path checked the folder. Both do now, here
func TestAFileIsAcceptedOnlyWhereItWasStaged(t *testing.T) {
	ctx := context.Background()
	svc, open, vault, repo := twoHalves()
	photo := mediatest.JPEG(8, 6)
	other := "reviews/0198f3a0-0000-7000-8000-000000000002"

	a := staged(t, svc, vault, "image/jpeg", photo)
	for name, dir := range map[string]string{
		"another product's reviews":  other,
		"the same product's options": "product-options/0198f3a0-0000-7000-8000-000000000001",
		"the folder above":           "reviews",
		"nowhere":                    "",
	} {
		if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: dir}); !refusedAs(err, ErrNotStagedHere, "MEDIA_UPLOAD_INVALID") {
			t.Errorf("accepted for %s: %v, want MEDIA_UPLOAD_INVALID", name, err)
		}
	}
	if !vault.objects[a.ObjectKey] || open.objects[a.ObjectKey] || repo.assets[a.ID].Status != AssetStatusPending {
		t.Error("a refusal for the wrong folder moved or removed the file - it is still good where it was staged")
	}

	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: uuid.New(), Dir: reviewsOf}); !refusedAs(err, ErrNotStagedHere, "MEDIA_UPLOAD_INVALID") {
		t.Errorf("an id that names nothing: %v, want MEDIA_UPLOAD_INVALID", err)
	}

	// An admin's library file - a banner, a product picture's source - is not a shopper's upload, wherever it sits
	banner := seedIn(repo, open, Public, "banners", "summer.jpg")
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: banner.ID, Dir: reviewsOf}); !refusedAs(err, ErrNotStagedHere, "MEDIA_UPLOAD_INVALID") {
		t.Errorf("a library file named as a review photo: %v, want MEDIA_UPLOAD_INVALID", err)
	}

	// Nor is one an admin uploaded into this very folder, private and unfinished though it is
	theirs := seedIn(repo, vault, Private, reviewsOf, "internal.jpg")
	admin := uuid.New()
	theirs.Status, theirs.CreatedBy = AssetStatusPending, &admin
	repo.assets[theirs.ID] = theirs
	vault.put(theirs.ObjectKey, photo)
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: theirs.ID, Dir: reviewsOf}); !refusedAs(err, ErrNotStagedHere, "MEDIA_UPLOAD_INVALID") {
		t.Errorf("an admin's private upload named as a review photo: %v, want MEDIA_UPLOAD_INVALID", err)
	}
	if open.objects[theirs.ObjectKey] {
		t.Error("an admin's private file was published by a shopper naming it")
	}

	// A file in the right folder that was taken back out of public reach - a rejected review's - is not staged either
	hidden := seedIn(repo, vault, Private, reviewsOf, "rejected.jpg")
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: hidden.ID, Dir: reviewsOf}); !refusedAs(err, ErrNotStagedHere, "MEDIA_UPLOAD_INVALID") {
		t.Errorf("a private, finished file named again: %v, want MEDIA_UPLOAD_INVALID", err)
	}
	if open.objects[hidden.ObjectKey] {
		t.Error("a file taken out of public reach was published again")
	}
}

// A review could name a file that was asked for and never sent
func TestAFileThatNeverArrivedIsNotAccepted(t *testing.T) {
	ctx := context.Background()
	svc, open, vault, repo := twoHalves()
	a := staged(t, svc, vault, "image/jpeg", nil)
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); !refusedAs(err, ErrUploadNotReceived, "MEDIA_UPLOAD_NOT_RECEIVED") {
		t.Errorf("accepted: %v, want MEDIA_UPLOAD_NOT_RECEIVED", err)
	}
	if got := repo.assets[a.ID]; got.Status != AssetStatusPending || got.Visibility != Private || len(open.objects) != 0 {
		t.Error("a file that never arrived was published or marked ready")
	}
	// It can still arrive and be accepted
	vault.put(a.ObjectKey, mediatest.JPEG(8, 6))
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); err != nil {
		t.Errorf("accepting it once it arrived: %v", err)
	}
}

func TestAStagedFileThatIsNotItsTypeIsDeletedNotPublished(t *testing.T) {
	ctx := context.Background()
	wrong := mediatest.Impostors()
	wrong["a PDF"] = mediatest.PDF()
	wrong["a page behind a JPEG's first bytes"] = append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, "<script>alert(document.domain)</script>"...)
	for what, body := range wrong {
		svc, open, vault, repo := twoHalves()
		a := staged(t, svc, vault, "image/jpeg", body)
		if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); !refusedAs(err, ErrTypeMismatch, "MEDIA_TYPE_MISMATCH") {
			t.Errorf("%s staged as a JPEG: %v, want MEDIA_TYPE_MISMATCH", what, err)
		}
		if len(open.objects) != 0 {
			t.Errorf("%s reached the media store", what)
		}
		if vault.objects[a.ObjectKey] {
			t.Errorf("%s was left in the private store", what)
		}
		if _, there := repo.assets[a.ID]; there {
			t.Errorf("%s kept its row", what)
		}
	}
	for mime, body := range mediatest.All() {
		svc, open, vault, _ := twoHalves()
		a := staged(t, svc, vault, mime, body)
		got, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf})
		if err != nil || !bytes.Equal(held(open, a.ObjectKey), body) {
			t.Errorf("a real %s: %v, published intact = %v", mime, err, bytes.Equal(held(open, a.ObjectKey), body))
			continue
		}
		// A size is recorded where the file has one that can be read, and nothing is invented where it can't
		if measurable := media.CanMeasure(mime); measurable != (got.Asset.Width != nil) {
			t.Errorf("%s: recorded %s", mime, dims(got.Asset))
		}
	}
}

// The signed URL outlives the accept by up to a quarter of an hour. Whatever is sent to it afterwards, or while the accept
// is under way, the file the shop serves is the one that was checked
func TestTheBytesPublishedAreTheBytesChecked(t *testing.T) {
	ctx := context.Background()
	photo, page := mediatest.JPEG(8, 6), []byte("<!DOCTYPE html><script>alert(document.domain)</script>")

	svc, open, vault, _ := twoHalves()
	a := staged(t, svc, vault, "image/jpeg", photo)
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); err != nil {
		t.Fatal(err)
	}
	vault.put(a.ObjectKey, page) // a late PUT to the signed URL lands where it was signed for
	if !bytes.Equal(held(open, a.ObjectKey), photo) {
		t.Fatal("a late upload replaced the published file")
	}
	body, _, err := svc.Open(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	served, _ := io.ReadAll(body)
	if !bytes.Equal(served, photo) {
		t.Error("the file served after a late upload is not the one that was accepted")
	}

	// The same PUT, timed to land between the check and the copy: there is no between - the file is read once
	svc, open, vault, _ = twoHalves()
	a = staged(t, svc, vault, "image/jpeg", photo)
	vault.reads = 0
	vault.onRead = func(key string) { vault.bodies[key] = page }
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); err != nil {
		t.Fatal(err)
	}
	if vault.reads != 1 {
		t.Errorf("the staged file was read %d times, want once", vault.reads)
	}
	if !bytes.Equal(held(open, a.ObjectKey), photo) {
		t.Error("the file published is not the one that was checked")
	}
}

// Development only: production refuses to start without a private store. The file is staged where it will be served from,
// and everything but the second store still holds
func TestWithNoPrivateStoreAStagedFileIsCheckedInPlace(t *testing.T) {
	ctx := context.Background()
	svc, open, repo := fixture()
	photo := mediatest.PNG(40, 30)

	a := staged(t, svc, open, "image/png", photo)
	if a.Visibility != Public || a.Status != AssetStatusPending {
		t.Fatalf("staged as %s/%s, want public and pending", a.Visibility, a.Status)
	}
	got, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf})
	if err != nil || got.WasPublished || got.Asset.Status != AssetStatusReady || got.Asset.Width == nil || *got.Asset.Width != 40 {
		t.Errorf("accept: %v, %s, %s", err, got.Asset.Status, dims(got.Asset))
	}
	if !bytes.Equal(held(open, a.ObjectKey), photo) {
		t.Error("the file was moved or rewritten with nowhere to move it to")
	}

	bad := staged(t, svc, open, "image/png", []byte("<svg onload=alert(1)>"))
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: bad.ID, Dir: reviewsOf}); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("a drawing staged as a PNG: %v, want ErrTypeMismatch", err)
	}
	if _, there := repo.assets[bad.ID]; there || open.objects[bad.ObjectKey] {
		t.Error("the refused file or its row was kept")
	}
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: "reviews/elsewhere"}); !errors.Is(err, ErrNotStagedHere) {
		t.Errorf("the wrong folder: %v, want ErrNotStagedHere", err)
	}
}

// What can go wrong half-way must leave nothing in the media store that no row calls public
func TestAnAcceptThatFailsHalfWayPublishesNothing(t *testing.T) {
	ctx := context.Background()
	photo := mediatest.JPEG(8, 6)

	svc, open, vault, repo := twoHalves()
	a := staged(t, svc, vault, "image/jpeg", photo)
	open.failWrite = errors.New("media store down")
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); err == nil || errors.Is(err, ErrTypeMismatch) {
		t.Fatalf("accept with the media store down: %v, want its error", err)
	}
	if !vault.objects[a.ObjectKey] || repo.assets[a.ID].Visibility != Private || repo.assets[a.ID].Status != AssetStatusPending {
		t.Error("the staged file or its row changed though nothing was published")
	}
	open.failWrite = nil
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); err != nil {
		t.Errorf("accepting again once the store is back: %v", err)
	}

	svc, open, vault, repo = twoHalves()
	a = staged(t, svc, vault, "image/jpeg", photo)
	repo.failMove = true
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); err == nil {
		t.Fatal("accept reported success though the row could not be written")
	}
	if open.objects[a.ObjectKey] {
		t.Error("a copy was left in the media store with its row still private")
	}
	if !vault.objects[a.ObjectKey] {
		t.Error("the staged file was removed though it was never published")
	}

	// A staged file the private store won't read is no verdict on it
	svc, _, vault, repo = twoHalves()
	a = staged(t, svc, vault, "image/jpeg", photo)
	vault.failRead = errors.New("private store down")
	if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); err == nil || errors.Is(err, ErrTypeMismatch) || errors.Is(err, ErrUploadNotReceived) {
		t.Errorf("accept with the private store unreadable: %v, want its error", err)
	}
	if _, there := repo.assets[a.ID]; !there || len(vault.deleted) != 0 {
		t.Error("a file that couldn't be read was deleted")
	}
}

// Two submissions of one form name the same file at the same moment. The second finds the file gone from where it was
// staged, because the first has published it
func TestASecondAcceptOfTheSameFileFindsItPublished(t *testing.T) {
	ctx := context.Background()
	svc, _, vault, repo := twoHalves()
	a := staged(t, svc, vault, "image/jpeg", mediatest.JPEG(8, 6))

	raced := false
	repo.onGet = func() {
		if raced {
			return
		}
		raced = true // the other submission wins, between this one reading the row and looking in the store
		if _, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf}); err != nil {
			t.Errorf("the first accept: %v", err)
		}
	}
	got, err := svc.AcceptStaged(ctx, AcceptInput{AssetID: a.ID, Dir: reviewsOf})
	if err != nil || got.Asset.Status != AssetStatusReady || got.Asset.Visibility != Public {
		t.Errorf("the second accept: %v, %s/%s - want the published file", err, got.Asset.Visibility, got.Asset.Status)
	}
}
