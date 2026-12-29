package e2e

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/e2ekit"
	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/objstore"
)

func (h *harness) requestReviewUpload(t *testing.T, ts *httptest.Server, channelID, productID, filename, mime string, size int) (optionUpload, []gqlError) {
	t.Helper()
	data, errs := h.gqlPostErrors(t, ts, channelID, fmt.Sprintf(
		`mutation { requestReviewMediaUpload(productId: %q, filename: %q, mimeType: %q, sizeBytes: %d) { assetId uploadUrl expiresAt } }`,
		productID, filename, mime, size))
	if len(errs) > 0 {
		return optionUpload{}, errs
	}
	return optionUpload{gqlField(t, data, "requestReviewMediaUpload", "assetId"), gqlField(t, data, "requestReviewMediaUpload", "uploadUrl")}, nil
}

func (h *harness) submitGuestReview(t *testing.T, ts *httptest.Server, channelID, productID string, files ...string) (map[string]any, []gqlError) {
	t.Helper()
	ids := make([]string, len(files))
	for i, f := range files {
		ids[i] = fmt.Sprintf("%q", f)
	}
	return h.gqlPostErrors(t, ts, channelID, fmt.Sprintf(
		`mutation { submitProductReview(input: {productId: %q, title: "Solid", answers: [], guestName: "Ana", mediaAssetIds: [%s]}) { id media { url mimeType width height } } }`,
		productID, strings.Join(ids, ",")))
}

// Scenario: a shopper attaches a photo to a review, over the storefront API and the routes a browser uses. The photo has no
// address until the review is submitted; then it is stored ready, at the size the file is
func TestAReviewPhotoIsStagedAndPublishedWithTheReview(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 20, 2000)
	scope := config.Scope{Kind: config.ScopeChannel, ChannelID: &f.Channel.ID}
	if _, err := h.D.Config.Set(h.Ctx, "reviews/policy/require_authentication", "false", scope); err != nil {
		t.Fatalf("let guests review: %v", err)
	}
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	chID, productID := f.Channel.ID.String(), f.Product.ID.String()
	photo := mediatest.JPEG(8, 6)

	// A review carries pictures and video
	if _, gerrs := h.requestReviewUpload(t, ts, chID, productID, "manual.pdf", "application/pdf", 100); codeOf(gerrs) != "MEDIA_INVALID_MIME_TYPE" {
		t.Errorf("a PDF for a review: %v, want MEDIA_INVALID_MIME_TYPE", gerrs)
	}

	up, gerrs := h.requestReviewUpload(t, ts, chID, productID, "front.jpg", "image/jpeg", len(photo))
	if len(gerrs) > 0 {
		t.Fatalf("request upload: %v", gerrs)
	}
	if !strings.HasPrefix(up.uploadURL, e2ekit.UploadOrigin+objstore.PrivateUploadPath) {
		t.Fatalf("the upload was signed for %s, want the private store's route", up.uploadURL)
	}
	if status := h.put(t, ts, up.uploadURL, "image/jpeg", photo); status/100 != 2 {
		t.Fatalf("the upload answered %d", status)
	}
	key := h.objectKeyOf(t, up.assetID)
	if status, _ := h.fetch(t, ts, e2ekit.UploadOrigin+objstore.FilesPath+key); status != http.StatusNotFound {
		t.Fatalf("a staged photo answers %d at the media address, want 404 - no review has named it", status)
	}

	// Eleven files are refused for being eleven, whatever they are
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = uuid.NewString()
	}
	if _, gerrs := h.submitGuestReview(t, ts, chID, productID, eleven...); codeOf(gerrs) != "REVIEW_TOO_MANY_FILES" {
		t.Errorf("eleven files: %v, want REVIEW_TOO_MANY_FILES", gerrs)
	}

	data, gerrs := h.submitGuestReview(t, ts, chID, productID, up.assetID, up.assetID)
	if len(gerrs) > 0 {
		t.Fatalf("submit review: %v", gerrs)
	}
	reviewID := gqlField(t, data, "submitProductReview", "id")
	var status, visibility string
	var width, height int
	if err := h.D.DB.QueryRow(`SELECT status, visibility, coalesce(width, 0), coalesce(height, 0) FROM media_assets WHERE id = $1`, up.assetID).Scan(&status, &visibility, &width, &height); err != nil {
		t.Fatal(err)
	}
	if status != "ready" || visibility != "public" || width != 8 || height != 6 {
		t.Errorf("the photo's row is %s/%s at %dx%d, want ready and public at the 8x6 the file is", status, visibility, width, height)
	}
	var attached int
	if err := h.D.DB.QueryRow(`SELECT count(*) FROM review_media WHERE review_id = $1 AND asset_id = $2`, reviewID, up.assetID).Scan(&attached); err != nil || attached != 1 {
		t.Errorf("the review holds the photo %d times (%v), want once", attached, err)
	}
	if code, served := h.fetch(t, ts, e2ekit.UploadOrigin+objstore.FilesPath+key); code != http.StatusOK || !bytes.Equal(served, photo) {
		t.Errorf("the review's photo answers %d with %d bytes, want the %d that were uploaded", code, len(served), len(photo))
	}

	// Another guest's review cannot take the same photo
	if _, gerrs := h.submitGuestReview(t, ts, chID, productID, up.assetID); codeOf(gerrs) != "MEDIA_UPLOAD_INVALID" {
		t.Errorf("a second review naming the first one's photo: %v, want MEDIA_UPLOAD_INVALID", gerrs)
	}
}
