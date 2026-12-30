package wiring

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	"github.com/skeletg/skelet/apps/backend/core/internal/datajob"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

// Files move over HTTP rather than GraphQL: a multipart upload streams straight into the object store, and a
// download streams straight back out, neither ever becoming a base64 string in a JSON document

const (
	dataJobsPath     = "/api/admin/data/jobs/"
	dataTemplatePath = "/api/admin/data/template"
)

const dataImportPath = "/api/admin/data/import" // exempt from the global body cap in http.go - that cap is sized for JSON payloads, and this store's own export is well past it

const maxImportUpload = 200 << 20 // bigger than any sane spreadsheet, small enough that a mis-click can't fill the disk

const multipartOverhead = 1 << 20 // headroom for the part headers and boundaries wrapping the file itself

var errUploadTooLarge = apperr.New("FILE_TOO_LARGE", apperr.ClassValidation, "upload exceeds the size limit")

// Fails past the cap rather than truncating - io.LimitReader would hand the importer a file cut mid-row
func capped(r io.Reader, limit int64) io.Reader {
	return io.MultiReader(io.LimitReader(r, limit), failAfter{r})
}

type failAfter struct{ r io.Reader }

func (f failAfter) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if n > 0 {
		return 0, errUploadTooLarge
	}
	if errors.Is(err, io.EOF) {
		return 0, io.EOF
	}
	return 0, err
}

func forbidden(w http.ResponseWriter, r *http.Request) {
	httpx.WriteError(w, r, http.StatusForbidden, auth.ErrForbidden)
}

// A file part past the parser's memory budget is spilled to the temp directory. The server deletes those only from the request it
// read the headers into, and a handler behind any middleware holds a copy of it - so the route that parsed the form removes them
func removeUploadTempFiles(r *http.Request) {
	if r.MultipartForm == nil {
		return
	}
	if err := r.MultipartForm.RemoveAll(); err != nil {
		slog.WarnContext(r.Context(), "upload: temp files left behind", "path", r.URL.Path, "err", err)
	}
}

// 401 for no session, so the dashboard renews it and asks again, 403 for a missing grant, 502 when the grants couldn't be read - a fault, which the writer logs with its cause
func refuse(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrUnauthenticated):
		httpx.WriteError(w, r, http.StatusUnauthorized, err)
	case errors.Is(err, auth.ErrForbidden):
		forbidden(w, r) // the bare sentinel, whatever the check wrapped it in: a route that answers "not yours" and "not there" alike cannot be read by probing
	case errors.Is(err, auth.ErrAdminOnly):
		httpx.WriteError(w, r, http.StatusForbidden, err)
	default:
		httpx.WriteError(w, r, http.StatusBadGateway, err)
	}
}

// denied answers a failed scope check 403, the status these routes have always given one. The check's own error is what is answered, so a grant
// that is missing reads FORBIDDEN and a grants lookup that failed is a fault in the log, not a silent "forbidden"
func denied(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, auth.ErrForbidden) {
		forbidden(w, r)
		return
	}
	httpx.WriteError(w, r, http.StatusForbidden, err)
}

func holdsAnywhere(r *http.Request, adminSvc *admin.Service, slug string) bool {
	return auth.HoldsAnywhere(r.Context(), adminSvc, slug)
}

func requireTransferPermission(r *http.Request, adminSvc *admin.Service, slug string, channelID uuid.UUID, global bool) error {
	return auth.RequireScopedOrGlobal(r.Context(), adminSvc, slug, channelID, global)
}

func dataImportHandler(svc *datajob.Service, adminSvc *admin.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			httpx.MethodNotAllowed(w, r)
			return
		}
		if err := auth.RequirePermission(r.Context(), adminSvc, "data.view"); err != nil {
			refuse(w, r, err)
			return
		}
		// This route is exempt from the global body cap, so bound it here: ParseMultipartForm spills non-file parts past its memory budget to disk, and without a ceiling a request made entirely of form FIELDS (no file part, so `capped` never sees it) fills the disk
		r.Body = http.MaxBytesReader(w, r.Body, maxImportUpload+multipartOverhead)
		// Only the non-file parts are buffered - the file itself stays a stream, so a 200MB upload is not 200MB of RAM
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				httpx.Refuse(w, r, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", apperr.ClassValidation, fmt.Sprintf("that upload is over the %d MB limit - split it", maxImportUpload>>20))
				return
			}
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.Invalid("expected a multipart upload: "+apperr.Quote(err)))
			return
		}
		defer removeUploadTempFiles(r)
		slug := r.FormValue("resource")
		r = r.WithContext(applog.With(r.Context(), "resource", slug)) // on every line from here, the refusal's included
		res, err := svc.Registry().Get(slug)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, err)
			return
		}
		if !res.CanImport() {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.Invalidf("%s cannot be imported", res.Label))
			return
		}
		channelID := uuid.Nil
		if raw := strings.TrimSpace(r.FormValue("channelId")); raw != "" {
			if channelID, err = uuid.Parse(raw); err != nil {
				httpx.WriteError(w, r, http.StatusBadRequest, apperr.InvalidField("channelId", "invalid channelId"))
				return
			}
		}
		if err := requireTransferPermission(r, adminSvc, res.ImportPermission, channelID, res.GlobalFor(dataio.DirectionImport)); err != nil {
			denied(w, r, err)
			return
		}
		by, err := auth.RequireActor(r.Context())
		if err != nil {
			denied(w, r, err)
			return
		}

		file, header, err := r.FormFile("file")
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.InvalidField("file", "no file in the upload"))
			return
		}
		defer file.Close()

		format := dataio.Format(strings.TrimSpace(r.FormValue("format")))
		if format == "" {
			format = formatFromFilename(header.Filename)
		}
		job, err := svc.QueueImport(r.Context(), datajob.ImportRequest{
			Resource:      slug,
			Format:        format,
			Options:       formOptions(res, r),
			ChannelID:     channelID,
			Locale:        strings.TrimSpace(r.FormValue("locale")),
			AdminID:       by.AdminID().UUID,
			IntegrationID: by.IntegrationID().UUID,
			DryRun:        isTruthy(r.FormValue("dryRun")),
			Filename:      header.Filename,
		}, capped(file, maxImportUpload))
		if errors.Is(err, errUploadTooLarge) {
			httpx.Refuse(w, r, http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", apperr.ClassValidation, fmt.Sprintf("that file is over the %d MB limit - split it", maxImportUpload>>20))
			return
		}
		if err != nil {
			// A refusal is answered as written; anything else is a fault, answered "internal error" and logged with its cause.
			// The statuses are the ones this route has always answered: 500 for INTERNAL, 400 for the rest
			status := http.StatusBadRequest
			if apperr.ClassOf(err) == apperr.ClassInternal {
				status = http.StatusInternalServerError
			}
			httpx.WriteError(w, r, status, err)
			return
		}
		httpx.WriteJSON(w, r, http.StatusOK, map[string]string{"id": job.ID.String(), "status": string(job.Status)})
	})
}

// Options arrive as opt.<name> form fields, so a resource declaring a new one needs no change here
func formOptions(res dataio.Resource, r *http.Request) map[string]string {
	out := map[string]string{}
	for _, def := range res.Options {
		if v := strings.TrimSpace(r.FormValue("opt." + def.Name)); v != "" {
			out[def.Name] = v
		}
	}
	return out
}

func formatFromFilename(name string) dataio.Format {
	for _, c := range dataio.Formats() {
		if strings.HasSuffix(strings.ToLower(name), "."+c.Extension()) {
			return c.Format()
		}
	}
	return dataio.FormatCSV
}

func isTruthy(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// Streamed through the app rather than presigned - a whole-customer-table CSV must not sit behind a link that outlives its session
func dataDownloadHandler(svc *datajob.Service, adminSvc *admin.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := auth.RequirePermission(r.Context(), adminSvc, "data.view"); err != nil {
			refuse(w, r, err)
			return
		}
		id, err := uuid.Parse(jobIDFromPath(r.URL.Path))
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.Invalid("invalid job id"))
			return
		}
		job, err := svc.Get(r.Context(), id)
		if err != nil {
			httpx.WriteError(w, r, http.StatusNotFound, err)
			return
		}
		res, err := svc.Registry().Get(job.Resource)
		if err != nil {
			forbidden(w, r) // a job of a resource this build no longer has: nobody holds a grant on it
			return
		}
		// An export holds what its viewer could list where it ran. An import's file is every row of an upload, and where that
		// upload took a global grant its channel is only the one the uploader happened to name - so reading it back does too
		if err := auth.RequireAllScopedOrGlobal(r.Context(), adminSvc, res.ViewPermissions(), job.ChannelID, res.GlobalFor(job.Direction)); err != nil {
			denied(w, r, err)
			return
		}
		body, _, err := svc.OpenArtifact(r.Context(), id)
		if err != nil {
			// DATA_JOB_NO_FILE once the file has passed its retention window; a store that cannot be read is a fault, under the 404 this route has always answered
			httpx.WriteError(w, r, http.StatusNotFound, err)
			return
		}
		defer body.Close()

		contentType, name := "application/octet-stream", sanitizeFilename(job.Filename)
		if codec, cerr := dataio.CodecFor(job.Format); cerr == nil {
			contentType = codec.ContentType()
			if job.Direction == dataio.DirectionImport {
				name = importDownloadName(job.Filename, codec.Extension())
			}
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", attachment(name))
		w.Header().Set("Cache-Control", "no-store")
		// A mid-stream error can no longer change the status line - the truncated file is the signal, and Stream logs it
		httpx.Stream(w, r, body)
	})
}

// A header-only file with one example row, so an admin never has to guess the columns
func dataTemplateHandler(svc *datajob.Service, adminSvc *admin.Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := auth.RequirePermission(r.Context(), adminSvc, "data.view"); err != nil {
			refuse(w, r, err)
			return
		}
		slug := r.URL.Query().Get("resource")
		res, err := svc.Registry().Get(slug)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, err)
			return
		}
		if !res.CanImport() {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.Invalidf("%s cannot be imported", res.Label))
			return
		}
		if !holdsAnywhere(r, adminSvc, res.ImportPermission) {
			forbidden(w, r)
			return
		}
		format := dataio.Format(r.URL.Query().Get("format"))
		if format == "" {
			format = dataio.FormatCSV
		}
		codec, err := dataio.CodecFor(format)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, err)
			return
		}
		w.Header().Set("Content-Type", codec.ContentType())
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-template.%s"`, slug, codec.Extension()))
		w.Header().Set("Cache-Control", "no-store")
		if err := svc.Registry().Template(r.Context(), slug, format, w); err != nil && r.Context().Err() == nil {
			slog.WarnContext(r.Context(), "import template cut short", "resource", slug, "format", format, "err", err)
		}
	})
}

// attachment encodes a non-ASCII name as filename* (RFC 6266), which browsers decode instead of mangling the raw bytes
func attachment(name string) string {
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return `attachment; filename="export"`
}

func jobIDFromPath(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i, p := range parts {
		if p == "jobs" && i+1 < len(parts) {
			return parts[i+1]
		}
	}
	return ""
}

// The longest name a download is offered under
const maxDownloadName = 120

// What an import's source file is served as. Its stored name is whatever the uploader called it, and the dashboard offering
// it back lends that name the store's word - so it always ends in the extension of the format it was read as, and
// stock.csv.exe arrives as stock.csv.exe.csv
func importDownloadName(stored, ext string) string {
	suffix := "." + ext
	stem := ""
	if stored != "" {
		stem = sanitizeFilename(stored)
	}
	if len(stem) >= len(suffix) && strings.EqualFold(stem[len(stem)-len(suffix):], suffix) {
		stem = stem[:len(stem)-len(suffix)]
	}
	if room := maxDownloadName - utf8.RuneCountInString(suffix); utf8.RuneCountInString(stem) > room {
		stem = string([]rune(stem)[:room])
	}
	if stem == "" {
		stem = "import"
	}
	return stem + suffix
}

// Quotes and control characters in a Content-Disposition let a crafted filename forge extra headers
func sanitizeFilename(name string) string {
	if name == "" {
		return "export.csv"
	}
	var b strings.Builder
	for _, r := range name {
		if r < 32 || r == '"' || r == '\\' || r == '/' {
			b.WriteRune('_')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
