package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/webform"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

func TestTheAdminFileRoutesAskForASessionFirst(t *testing.T) {
	id := uuid.NewString()
	for name, tc := range map[string]struct {
		h              http.Handler
		method, target string
	}{
		"a library file":     {mediaFileHandler(nil, nil, nil, nil), http.MethodGet, mediaFilePath + id},
		"a smaller copy":     {mediaFileHandler(nil, nil, nil, nil), http.MethodGet, mediaFilePath + id + "?w=640"},
		"an SVG upload":      {mediaSVGHandler(nil, nil), http.MethodPost, mediaSVGPath},
		"a form upload":      {webformFileHandler(nil, nil), http.MethodGet, webformFilePath + id + "/files/cv"},
		"an export":          {dataDownloadHandler(nil, nil), http.MethodGet, "/api/admin/data/jobs/" + id + "/file"},
		"an import":          {dataImportHandler(nil, nil), http.MethodPost, "/api/admin/data/import"},
		"an import template": {dataTemplateHandler(nil, nil), http.MethodGet, "/api/admin/data/template?resource=products"},
	} {
		rec := httptest.NewRecorder()
		tc.h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, strings.NewReader("")))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s with no session: %d, want 401", name, rec.Code)
		}
	}
}

func TestARefusalSaysWhetherASessionWouldHelp(t *testing.T) {
	applogtest.Capture(t)
	for err, want := range map[error]struct {
		status      int
		code, class string
	}{
		auth.ErrUnauthenticated:                         {http.StatusUnauthorized, "UNAUTHENTICATED", "UNAUTHENTICATED"},
		&auth.ScopedDenial{Slug: "media.private.view"}:  {http.StatusForbidden, "FORBIDDEN", "FORBIDDEN"},
		auth.ErrForbidden:                               {http.StatusForbidden, "FORBIDDEN", "FORBIDDEN"},
		auth.ErrAdminOnly:                               {http.StatusForbidden, "ADMIN_ONLY", "FORBIDDEN"},
		errors.New("check permission: pq: conn closed"): {http.StatusBadGateway, "INTERNAL", "INTERNAL"},
	} {
		rec := httptest.NewRecorder()
		refuse(rec, httptest.NewRequest(http.MethodGet, "/api/admin/media/file/x", nil), err)
		var body struct {
			Error struct{ Code, Class, Message string }
		}
		if jerr := json.Unmarshal(rec.Body.Bytes(), &body); jerr != nil {
			t.Fatalf("%v: the body is not the JSON error body: %s", err, rec.Body)
		}
		if rec.Code != want.status || body.Error.Code != want.code || body.Error.Class != want.class {
			t.Errorf("%v: %d %s, want %d %s/%s", err, rec.Code, rec.Body, want.status, want.code, want.class)
		}
		if strings.Contains(rec.Body.String(), "pq:") {
			t.Errorf("the cause reached the caller: %s", rec.Body)
		}
	}
}

// What a denied scope check and a bare refusal answer must be the same bytes, or the wording tells a prober which ids exist
func TestEveryForbiddenReadsTheSame(t *testing.T) {
	applogtest.Capture(t)
	answer := func(write func(http.ResponseWriter, *http.Request)) string {
		rec := httptest.NewRecorder()
		write(rec, httptest.NewRequest(http.MethodGet, "/api/admin/webforms/submissions/x/files/cv", nil))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("got %d: %s", rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	bare := answer(forbidden)
	for name, got := range map[string]string{
		"a scoped denial through refuse": answer(func(w http.ResponseWriter, r *http.Request) {
			refuse(w, r, fmt.Errorf("channel 7: %w", &auth.ScopedDenial{Slug: "webforms.submissions_view"}))
		}),
		"a scoped denial through denied": answer(func(w http.ResponseWriter, r *http.Request) {
			denied(w, r, fmt.Errorf("channel 7: %w", &auth.ScopedDenial{Slug: "data.import"}))
		}),
		"a submission that is not there": answer(func(w http.ResponseWriter, r *http.Request) {
			unknownOrFailed(w, r, fmt.Errorf("lookup: %w", webform.ErrSubmissionNotFound), webform.ErrSubmissionNotFound)
		}),
	} {
		if got != bare {
			t.Errorf("%s reads %s, a bare refusal %s", name, got, bare)
		}
	}
}

func TestTheSVGRouteRefusesAHalfItDoesNotKnow(t *testing.T) {
	for _, half := range []string{"PRIVATE", "secret", " private"} {
		body := &strings.Builder{}
		form := multipart.NewWriter(body)
		part, _ := form.CreateFormFile("file", "seal.svg")
		_, _ = part.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
		_ = form.WriteField("visibility", half)
		_ = form.Close()
		req := httptest.NewRequest(http.MethodPost, mediaSVGPath, strings.NewReader(body.String()))
		req.Header.Set("Content-Type", form.FormDataContentType())
		rec := httptest.NewRecorder()
		mediaSVGHandler(nil, grantsAll{}).ServeHTTP(rec, req.WithContext(auth.WithAdmin(req.Context(), &auth.Claims{AdminID: uuid.New()})))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("visibility %q: %d, want 400", half, rec.Code)
		}
	}
}

type grantsAll struct{}

func (grantsAll) HasPermission(context.Context, uuid.UUID, string) (bool, error) { return true, nil }
func (grantsAll) HasGlobalPermission(context.Context, uuid.UUID, string) (bool, error) {
	return true, nil
}
func (grantsAll) HasChannelPermission(context.Context, uuid.UUID, string, uuid.UUID, *string) (bool, error) {
	return true, nil
}
