package wiring

import (
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	"github.com/skeletg/skelet/apps/backend/core/internal/datajob"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// Every job's file is the same three bytes: these tests are about who gets it and what it is called
type sameBlobs struct{}

func (sameBlobs) UploadStream(context.Context, string, string, io.Reader) error { return nil }
func (sameBlobs) GetStream(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader([]byte("sku"))), nil
}
func (sameBlobs) Delete(context.Context, string) error { return nil }

type downloadRig struct {
	*actorsRig
	t       *testing.T
	handler http.Handler
}

// Two resources that differ in the one way the rule turns on: products import only on a global grant, stock on a channel's
func newDownloadRig(t *testing.T) *downloadRig {
	t.Helper()
	rig := &downloadRig{actorsRig: newActorsRig(t), t: t}
	conn := testdb.Require(t)
	reg := dataio.NewRegistry()
	both := func(slug, view, manage string, globalImport bool) dataio.Resource {
		return dataio.Resource{Slug: slug, Label: slug, ViewPermission: view, ImportPermission: manage, RequireGlobalImport: globalImport,
			Fields:      []dataio.Field{{Name: "sku", Label: "SKU", Identifier: true}},
			NewExporter: func(context.Context, dataio.Opts) (dataio.Exporter, error) { return nil, nil },
			NewImporter: func(context.Context, dataio.Opts) (dataio.Importer, error) { return nil, nil }}
	}
	reg.Register(both("dl-products", "catalog.view", "catalog.manage", true))
	reg.Register(both("dl-stock", "inventory.view", "inventory.manage", false))
	rig.handler = dataDownloadHandler(datajob.New(db.New(conn), reg, sameBlobs{}), rig.admins)
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM data_jobs WHERE resource LIKE 'dl-%'`) })
	return rig
}

func (r *downloadRig) job(direction, resource, format, filename string, channel uuid.UUID) uuid.UUID {
	r.t.Helper()
	var id uuid.UUID
	if err := testdb.Require(r.t).QueryRow(`INSERT INTO data_jobs (direction, resource, format, status, channel_id, filename, object_key, byte_size)
		VALUES ($1, $2, $3, 'succeeded', $4, $5, 'data-jobs/x', 3) RETURNING id`, direction, resource, format, channel, filename).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	return id
}

func (r *downloadRig) download(as admin.AdminUser, job uuid.UUID) *httptest.ResponseRecorder {
	r.t.Helper()
	req := httptest.NewRequest(http.MethodGet, dataJobsPath+job.String()+"/download", nil)
	req = req.WithContext(auth.WithAdmin(req.Context(), &auth.Claims{AdminID: as.ID, Email: as.Email}))
	rec := httptest.NewRecorder()
	r.handler.ServeHTTP(rec, req)
	return rec
}

func (r *downloadRig) servedName(as admin.AdminUser, job uuid.UUID) string {
	r.t.Helper()
	rec := r.download(as, job)
	if rec.Code != http.StatusOK {
		r.t.Fatalf("download: %d %s", rec.Code, rec.Body.String())
	}
	_, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil {
		r.t.Fatalf("Content-Disposition %q: %v", rec.Header().Get("Content-Disposition"), err)
	}
	return params["filename"]
}

func viewOn(ch *uuid.UUID, slugs ...string) []admin.RolePermissionScopeInput {
	out := make([]admin.RolePermissionScopeInput, len(slugs))
	for i, s := range slugs {
		out[i] = admin.RolePermissionScopeInput{PermissionSlug: s, ChannelID: ch}
	}
	return out
}

// A product import needs the global grant to upload, and its source file is every row of that upload. It was handed to
// anyone who could view products on the one channel the upload happened to name
func TestAnImportsSourceFileIsDownloadedUnderTheImportsRule(t *testing.T) {
	rig := newDownloadRig(t)
	a := rig.channel
	scoped := rig.admin(t, rig.role(t, viewOn(&a, "data.view", "catalog.view", "inventory.view")...))
	global := rig.admin(t, rig.role(t, viewOn(nil, "data.view", "catalog.view")...))

	products := rig.job("import", "dl-products", "csv", "products.csv", a)
	if rec := rig.download(scoped, products); rec.Code != http.StatusForbidden {
		t.Errorf("a channel's viewer downloading a global import's file: %d, want 403", rec.Code)
	}
	if rec := rig.download(global, products); rec.Code != http.StatusOK || rec.Body.String() != "sku" {
		t.Errorf("a global viewer: %d %q, want the file", rec.Code, rec.Body.String())
	}

	// An import that a channel's grant can queue is that channel's to read back, as before
	stock := rig.job("import", "dl-stock", "csv", "stock.csv", a)
	if rec := rig.download(scoped, stock); rec.Code != http.StatusOK {
		t.Errorf("a channel's viewer downloading that channel's stock import: %d, want 200", rec.Code)
	}
	elsewhere := rig.job("import", "dl-stock", "csv", "stock.csv", rig.other)
	if rec := rig.download(scoped, elsewhere); rec.Code != http.StatusForbidden {
		t.Errorf("another channel's stock import: %d, want 403", rec.Code)
	}
}

// What an export holds is what its viewer could already list, so its rule is the view permission where the export ran
func TestAnExportsDownloadRuleIsUnchanged(t *testing.T) {
	rig := newDownloadRig(t)
	a := rig.channel
	scoped := rig.admin(t, rig.role(t, viewOn(&a, "data.view", "catalog.view")...))

	if rec := rig.download(scoped, rig.job("export", "dl-products", "csv", "products-2026-12-29.csv", a)); rec.Code != http.StatusOK {
		t.Errorf("a channel's viewer downloading that channel's export: %d, want 200", rec.Code)
	}
	if rec := rig.download(scoped, rig.job("export", "dl-products", "csv", "products.csv", rig.other)); rec.Code != http.StatusForbidden {
		t.Errorf("another channel's export: %d, want 403", rec.Code)
	}
	if name := rig.servedName(scoped, rig.job("export", "dl-products", "csv", "products-2026-12-29.csv", a)); name != "products-2026-12-29.csv" {
		t.Errorf("an export served as %q, want its own name", name)
	}
}

// The name is the uploader's, stored as it came. Served back as it came, a file an admin trusts because the dashboard
// offered it could be called stock.csv.exe
func TestAnImportsSourceFileIsServedAsTheKindOfFileItIs(t *testing.T) {
	rig := newDownloadRig(t)
	a := rig.channel
	viewer := rig.admin(t, rig.role(t, viewOn(nil, "data.view", "inventory.view")...))

	for name, tc := range map[string]struct{ stored, format, want string }{
		"already right":               {"stock.csv", "csv", "stock.csv"},
		"another case":                {"STOCK.CSV", "csv", "STOCK.csv"},
		"an executable":               {"stock.csv.exe", "csv", "stock.csv.exe.csv"},
		"a page":                      {"stock.html", "csv", "stock.html.csv"},
		"the other format's name":     {"stock.csv", "jsonl", "stock.csv.jsonl"},
		"jsonl":                       {"stock.jsonl", "jsonl", "stock.jsonl"},
		"no name":                     {"", "csv", "import.csv"},
		"only an extension":           {".csv", "csv", "import.csv"},
		"a path and a quote":          {`../../etc/"passwd`, "csv", `.._.._etc__passwd.csv`},
		"a line break":                {"stock\r\nSet-Cookie: x=1.csv", "csv", "stock__Set-Cookie: x=1.csv"},
		"two hundred and more":        {strings.Repeat("a", 300) + ".csv", "csv", strings.Repeat("a", 116) + ".csv"},
		"long, in another alphabet":   {strings.Repeat("ж", 300) + ".exe", "jsonl", strings.Repeat("ж", 114) + ".jsonl"},
		"long, the extension mid-way": {strings.Repeat("a", 118) + ".csv" + strings.Repeat("b", 100), "csv", strings.Repeat("a", 116) + ".csv"},
	} {
		got := rig.servedName(viewer, rig.job("import", "dl-stock", tc.format, tc.stored, a))
		if got != tc.want {
			t.Errorf("%s: %q served as %q, want %q", name, tc.stored, got, tc.want)
		}
		if n := utf8.RuneCountInString(got); n > 120 {
			t.Errorf("%s: served name is %d characters, want at most 120", name, n)
		}
	}
}
