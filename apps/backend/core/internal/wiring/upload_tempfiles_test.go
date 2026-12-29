package wiring

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	"github.com/skeletg/skelet/apps/backend/core/internal/datajob"
	"github.com/skeletg/skelet/apps/backend/core/internal/medialibrary"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// A multipart body whose file part is big enough to spill out of the parser's memory budget onto disk
func spillingUpload(t *testing.T, fields map[string]string, fileField, filename string, file []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	part, err := mw.CreateFormFile(fileField, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(file); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	return &body, mw.FormDataContentType()
}

// Points the process's temp directory at an empty one, and says what is left in it
func watchedTempDir(t *testing.T) func() []string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	return func() []string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		return names
	}
}

func importableRegistry() *dataio.Registry {
	reg := dataio.NewRegistry()
	reg.Register(dataio.Resource{
		Slug: "things", Label: "Things", Group: "Test", ViewPermission: "test.view", ImportPermission: "test.manage",
		Fields:      []dataio.Field{{Name: "sku", Type: dataio.FieldText, Identifier: true, Required: true}},
		NewImporter: func(context.Context, dataio.Opts) (dataio.Importer, error) { return nil, nil },
	})
	return reg
}

func asSuperuser(r *http.Request) *http.Request {
	return r.WithContext(auth.WithAdmin(r.Context(), &auth.Claims{IsSuperuser: true}))
}

func asToken(r *http.Request, slugs ...string) *http.Request {
	perms := map[string]struct{}{}
	for _, s := range slugs {
		perms[s] = struct{}{}
	}
	return r.WithContext(auth.WithApiToken(r.Context(), &auth.ApiTokenClaims{Name: "test", Permissions: perms}))
}

type svgStore struct{ medialibrary.Storage }

func (svgStore) MaxUploadBytes() int64                                  { return 10 << 20 }
func (svgStore) PutBytes(context.Context, string, []byte, string) error { return nil }
func (svgStore) PublicURL(key string) string                            { return "https://media.test/" + key }
func (svgStore) HasPublicBase() bool                                    { return true }

type svgRepo struct{ medialibrary.Repository }

func (svgRepo) CreateAsset(_ context.Context, a medialibrary.Asset) (medialibrary.Asset, error) {
	return a, nil
}

// The server only removes a multipart form's temp files from the request it parsed the headers into, and every handler
// here is handed a copy of that request - so a route that parses a form has to remove them itself, on every way out
func TestUploadRoutesRemoveTempFiles(t *testing.T) {
	csv := []byte("sku\n" + strings.Repeat("A-0001\n", 300_000)) // ~2 MiB, past the import route's 1 MiB of memory
	notSVG := bytes.Repeat([]byte("not an svg "), 10_000)        // ~110 KiB, past the SVG route's 64 KiB
	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><path d="M0 0` + strings.Repeat(" L1 1", 20_000) + `"/></svg>`)

	imports := dataImportHandler(datajob.New(nil, importableRegistry(), nil), nil)
	svgs := mediaSVGHandler(medialibrary.NewService(svgRepo{}, svgStore{}, ""), nil)

	cases := []struct {
		name    string
		handler http.Handler
		path    string
		fields  map[string]string
		field   string
		file    []byte
		as      func(*http.Request) *http.Request
		want    int
	}{
		{"import of an unknown resource", imports, dataImportPath, map[string]string{"resource": "nope"}, "file", csv, asSuperuser, http.StatusBadRequest},
		{"import the caller may not run", imports, dataImportPath, map[string]string{"resource": "things"}, "file", csv,
			func(r *http.Request) *http.Request { return asToken(r, "data.view") }, http.StatusForbidden},
		{"import with its file under another name", imports, dataImportPath, map[string]string{"resource": "things"}, "attachment", csv, asSuperuser, http.StatusBadRequest},
		{"svg with a visibility that isn't one", svgs, mediaSVGPath, map[string]string{"visibility": "hidden"}, "file", notSVG, asSuperuser, http.StatusBadRequest},
		{"svg that isn't an svg", svgs, mediaSVGPath, nil, "file", notSVG, asSuperuser, http.StatusBadRequest},
		{"svg that is stored", svgs, mediaSVGPath, nil, "file", svg, asSuperuser, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			left := watchedTempDir(t)
			body, contentType := spillingUpload(t, tc.fields, tc.field, "upload.bin", tc.file)
			req := httptest.NewRequest(http.MethodPost, tc.path, body)
			req.Header.Set("Content-Type", contentType)
			rec := httptest.NewRecorder()
			tc.handler.ServeHTTP(rec, tc.as(req))
			if rec.Code != tc.want {
				t.Fatalf("status = %d (%s), want %d", rec.Code, strings.TrimSpace(rec.Body.String()), tc.want)
			}
			if names := left(); len(names) != 0 {
				t.Errorf("temp files left behind: %v", names)
			}
		})
	}
}
