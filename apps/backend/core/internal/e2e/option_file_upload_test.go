package e2e

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/catalog"
	"github.com/skeletg/skelet/apps/backend/core/internal/e2ekit"
	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
	"github.com/skeletg/skelet/apps/backend/core/lib/objstore"
)

func codeOf(errs []gqlError) string {
	if len(errs) == 0 {
		return ""
	}
	code, _ := errs[0].Extensions["code"].(string)
	return code
}

// The address a signed upload or a stored file has on this run's own server
func onServer(ts *httptest.Server, address string) string {
	return strings.Replace(address, e2ekit.UploadOrigin, ts.URL, 1)
}

// What a browser does with a signed upload URL
func (h *harness) put(t *testing.T, ts *httptest.Server, uploadURL, contentType string, body []byte) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, onServer(ts, uploadURL), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("put upload: %v", err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func (h *harness) fetch(t *testing.T, ts *httptest.Server, address string) (int, []byte) {
	t.Helper()
	resp, err := ts.Client().Get(onServer(ts, address))
	if err != nil {
		t.Fatalf("get %s: %v", address, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, body
}

func (h *harness) objectKeyOf(t *testing.T, assetID string) string {
	t.Helper()
	var key string
	if err := h.D.DB.QueryRow(`SELECT object_key FROM media_assets WHERE id = $1`, assetID).Scan(&key); err != nil {
		t.Fatalf("asset %s: %v", assetID, err)
	}
	return key
}

type optionUpload struct{ assetID, uploadURL string }

func (h *harness) requestOptionUpload(t *testing.T, ts *httptest.Server, channelID, sku, optionID, filename, mime string, size int) (optionUpload, []gqlError) {
	t.Helper()
	data, errs := h.gqlPostErrors(t, ts, channelID, fmt.Sprintf(
		`mutation { requestProductOptionFileUpload(sku: %q, optionId: %q, filename: %q, mimeType: %q, sizeBytes: %d) { assetId uploadUrl expiresAt } }`,
		sku, optionID, filename, mime, size))
	if len(errs) > 0 {
		return optionUpload{}, errs
	}
	return optionUpload{gqlField(t, data, "requestProductOptionFileUpload", "assetId"), gqlField(t, data, "requestProductOptionFileUpload", "uploadUrl")}, nil
}

const cartWithFiles = `{ id lines { id quantity options { textValue fileUrl } } }`

func (h *harness) addWithFile(t *testing.T, ts *httptest.Server, channelID, cartID, sku, optionID, assetID string) (map[string]any, []gqlError) {
	t.Helper()
	return h.gqlPostErrors(t, ts, channelID, fmt.Sprintf(
		`mutation { addConfiguredToCart(input: {cartId: %q, sku: %q, quantity: 1, options: [{optionId: %q, fileAssetId: %q}]}) %s }`,
		cartID, sku, optionID, assetID, cartWithFiles))
}

// The file a line carries, as the storefront reads it off the cart
func lineFile(t *testing.T, data map[string]any) (name, address string) {
	t.Helper()
	c, _ := data["addConfiguredToCart"].(map[string]any)
	lines, _ := c["lines"].([]any)
	if len(lines) != 1 {
		t.Fatalf("%d cart lines, want 1: %v", len(lines), data)
	}
	options, _ := lines[0].(map[string]any)["options"].([]any)
	if len(options) != 1 {
		t.Fatalf("%d options on the line, want the file: %v", len(options), lines[0])
	}
	o := options[0].(map[string]any)
	return o["textValue"].(string), o["fileUrl"].(string)
}

// Scenario: a shopper uploads artwork for a product and adds it to a cart, over the storefront API and the routes a browser
// uses. Until the cart names the file it sits where nothing serves it; in the cart it has an address that works
func TestAnOptionFileIsStagedPrivatelyAndPublishedInTheCart(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 20, 2000)
	opt, err := h.D.Catalog.AddProductOption(h.Ctx, catalog.AddProductOptionInput{
		ProductID: f.Product.ID, InputType: catalog.OptionInputFile, IsRequired: true, Locale: "en", Title: "Artwork", FileExtensions: "pdf",
	})
	if err != nil {
		t.Fatalf("add file option: %v", err)
	}
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	chID, sku, optID := f.Channel.ID.String(), f.Product.SKU, opt.ID.String()
	artwork := mediatest.PDF()

	data, errs := h.gqlPost(t, ts, chID, `mutation { createGuestCart { id } }`)
	if len(errs) > 0 {
		t.Fatalf("createGuestCart: %v", errs)
	}
	cartID := gqlField(t, data, "createGuestCart", "id")

	up, gerrs := h.requestOptionUpload(t, ts, chID, sku, optID, "Artwork Final.pdf", "application/pdf", len(artwork))
	if len(gerrs) > 0 {
		t.Fatalf("request upload: %v", gerrs)
	}
	if !strings.HasPrefix(up.uploadURL, e2ekit.UploadOrigin+objstore.PrivateUploadPath) {
		t.Fatalf("the upload was signed for %s, want the private store's route", up.uploadURL)
	}
	if status := h.put(t, ts, up.uploadURL, "application/pdf", artwork); status/100 != 2 {
		t.Fatalf("the upload answered %d", status)
	}
	key := h.objectKeyOf(t, up.assetID)
	if status, _ := h.fetch(t, ts, e2ekit.UploadOrigin+objstore.FilesPath+key); status != http.StatusNotFound {
		t.Fatalf("a staged file answers %d at the media address, want 404 - nobody has accepted it", status)
	}

	added, gerrs := h.addWithFile(t, ts, chID, cartID, sku, optID, up.assetID)
	if len(gerrs) > 0 {
		t.Fatalf("add to cart: %v", gerrs)
	}
	name, address := lineFile(t, added)
	if name != "Artwork-Final.pdf" || !strings.HasSuffix(address, key) {
		t.Errorf("the line carries %q at %q, want the stored name at the address of %s", name, address, key)
	}
	status, served := h.fetch(t, ts, address)
	if status != http.StatusOK || !bytes.Equal(served, artwork) {
		t.Errorf("the line's file answers %d with %d bytes, want the %d that were uploaded", status, len(served), len(artwork))
	}
	var visibility, state string
	if err := h.D.DB.QueryRow(`SELECT visibility, status FROM media_assets WHERE id = $1`, up.assetID).Scan(&visibility, &state); err != nil || visibility != "public" || state != "ready" {
		t.Errorf("the file's row is %s/%s (%v), want public and ready", visibility, state, err)
	}

	// The same file again - the shopper adds the product a second time - is the same file, not a refusal
	again, gerrs := h.addWithFile(t, ts, chID, cartID, sku, optID, up.assetID)
	if len(gerrs) > 0 {
		t.Fatalf("adding the same file again: %v", gerrs)
	}
	if _, second := lineFile(t, again); second != address {
		t.Errorf("the second add carries %q, want the same %q", second, address)
	}

	// The signed URL still works: it was signed for a quarter of an hour, and for this many bytes. A different file sent to
	// it now lands where it was signed for, and changes nothing a shopper or the shop can fetch
	late := bytes.Repeat([]byte("x"), len(artwork))
	if status := h.put(t, ts, up.uploadURL, "application/pdf", late); status/100 != 2 {
		t.Fatalf("the late upload answered %d, want it taken - the URL has not expired", status)
	}
	if status, served := h.fetch(t, ts, address); status != http.StatusOK || !bytes.Equal(served, artwork) {
		t.Errorf("after a late upload to the signed URL the cart's file answers %d and is no longer the one that was accepted", status)
	}
}

// Scenario: what the option's rule and the staging refuse, each with a code the storefront can word
func TestAnOptionFileThatIsNotWhatItClaimsIsRefused(t *testing.T) {
	h := newHarness(t)
	f := h.NewStore(t, 20, 2000)
	g := h.NewStore(t, 20, 2000)
	opt, err := h.D.Catalog.AddProductOption(h.Ctx, catalog.AddProductOptionInput{
		ProductID: f.Product.ID, InputType: catalog.OptionInputFile, Locale: "en", Title: "Artwork", FileExtensions: "pdf",
	})
	if err != nil {
		t.Fatalf("add file option: %v", err)
	}
	ts := httptest.NewServer(h.D.Root.Handler)
	defer ts.Close()
	chID, sku, optID := f.Channel.ID.String(), f.Product.SKU, opt.ID.String()

	data, errs := h.gqlPost(t, ts, chID, `mutation { createGuestCart { id } }`)
	if len(errs) > 0 {
		t.Fatalf("createGuestCart: %v", errs)
	}
	cartID := gqlField(t, data, "createGuestCart", "id")

	// Before anything is signed: the name and the declared type have to agree, and both with the option
	for name, tc := range map[string]struct{ filename, mime string }{
		"a PDF name declared a PNG":  {"x.pdf", "image/png"},
		"a PNG on a PDF-only option": {"x.png", "image/png"},
		"a name with no extension":   {"artwork", "application/pdf"},
	} {
		if _, gerrs := h.requestOptionUpload(t, ts, chID, sku, optID, tc.filename, tc.mime, 100); codeOf(gerrs) != "FILE_TYPE_NOT_ALLOWED" {
			t.Errorf("%s: %v, want FILE_TYPE_NOT_ALLOWED", name, gerrs)
		}
	}

	// A page, named and declared a PDF. It is signed - nothing has read it yet - and refused where it would have gone public
	page := []byte("<!DOCTYPE html><script>alert(document.domain)</script>")
	up, gerrs := h.requestOptionUpload(t, ts, chID, sku, optID, "terms.pdf", "application/pdf", len(page))
	if len(gerrs) > 0 {
		t.Fatalf("request upload: %v", gerrs)
	}
	if status := h.put(t, ts, up.uploadURL, "application/pdf", page); status/100 != 2 {
		t.Fatalf("the upload answered %d", status)
	}
	key := h.objectKeyOf(t, up.assetID)
	if _, gerrs := h.addWithFile(t, ts, chID, cartID, sku, optID, up.assetID); codeOf(gerrs) != "MEDIA_TYPE_MISMATCH" {
		t.Errorf("a page added as a PDF: %v, want MEDIA_TYPE_MISMATCH", gerrs)
	}
	if status, _ := h.fetch(t, ts, e2ekit.UploadOrigin+objstore.FilesPath+key); status != http.StatusNotFound {
		t.Errorf("the page answers %d at the media address, want 404", status)
	}
	var left int
	if err := h.D.DB.QueryRow(`SELECT count(*) FROM media_assets WHERE id = $1`, up.assetID).Scan(&left); err != nil || left != 0 {
		t.Errorf("the refused file's row: %d left (%v), want it deleted", left, err)
	}

	// Asked for and never sent
	never, gerrs := h.requestOptionUpload(t, ts, chID, sku, optID, "art.pdf", "application/pdf", 100)
	if len(gerrs) > 0 {
		t.Fatalf("request upload: %v", gerrs)
	}
	if _, gerrs := h.addWithFile(t, ts, chID, cartID, sku, optID, never.assetID); codeOf(gerrs) != "MEDIA_UPLOAD_NOT_RECEIVED" {
		t.Errorf("a file that was never sent: %v, want MEDIA_UPLOAD_NOT_RECEIVED", gerrs)
	}

	// Another product's upload, and an id that is nobody's
	otherOpt, err := h.D.Catalog.AddProductOption(h.Ctx, catalog.AddProductOptionInput{
		ProductID: g.Product.ID, InputType: catalog.OptionInputFile, Locale: "en", Title: "Artwork",
	})
	if err != nil {
		t.Fatalf("add file option: %v", err)
	}
	theirs, gerrs := h.requestOptionUpload(t, ts, g.Channel.ID.String(), g.Product.SKU, otherOpt.ID.String(), "art.pdf", "application/pdf", len(mediatest.PDF()))
	if len(gerrs) > 0 {
		t.Fatalf("request upload: %v", gerrs)
	}
	if status := h.put(t, ts, theirs.uploadURL, "application/pdf", mediatest.PDF()); status/100 != 2 {
		t.Fatalf("the upload answered %d", status)
	}
	for name, id := range map[string]string{"another product's file": theirs.assetID, "an id that names nothing": uuid.NewString()} {
		if _, gerrs := h.addWithFile(t, ts, chID, cartID, sku, optID, id); codeOf(gerrs) != "MEDIA_UPLOAD_INVALID" {
			t.Errorf("%s: %v, want MEDIA_UPLOAD_INVALID", name, gerrs)
		}
	}
	if status, _ := h.fetch(t, ts, e2ekit.UploadOrigin+objstore.FilesPath+h.objectKeyOf(t, theirs.assetID)); status != http.StatusNotFound {
		t.Errorf("another product's staged file answers %d after being named in the wrong cart, want 404", status)
	}
}
