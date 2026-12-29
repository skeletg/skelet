package wiring

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/datajob"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

type discardBlobs struct{}

func (discardBlobs) UploadStream(_ context.Context, _, _ string, body io.Reader) error {
	_, err := io.Copy(io.Discard, body)
	return err
}

func (discardBlobs) GetStream(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(bytes.NewReader(nil)), nil
}

func (discardBlobs) Delete(context.Context, string) error { return nil }

// The way out that matters most: an import that is accepted, which is every real one
func TestAQueuedImportLeavesNoTempFile(t *testing.T) {
	conn := testdb.Require(t)
	if _, err := conn.Exec(`DELETE FROM data_jobs`); err != nil {
		t.Fatal(err)
	}
	left := watchedTempDir(t)
	handler := dataImportHandler(datajob.New(db.New(conn), importableRegistry(), discardBlobs{}), nil)

	csv := []byte("sku\n" + strings.Repeat("A-0001\n", 300_000))
	body, contentType := spillingUpload(t, map[string]string{"resource": "things"}, "file", "things.csv", csv)
	req := httptest.NewRequest(http.MethodPost, dataImportPath, body)
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, asSuperuser(req))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d (%s), want 200", rec.Code, strings.TrimSpace(rec.Body.String()))
	}
	if names := left(); len(names) != 0 {
		t.Errorf("temp files left behind: %v", names)
	}
}
