package wiring

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/skeletg/skelet/apps/backend/core/internal/media"
	"github.com/skeletg/skelet/apps/backend/core/internal/medialibrary"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

// SVG skips the GraphQL presign every other format uses, because the bytes must pass THROUGH the
// server to be sanitized - see media.SanitizeSVG and medialibrary.UploadSVG for the reasoning
const mediaSVGPath = "/api/admin/media/svg"

const maxSVGUpload = 2 << 20 // generous for a logo, and the storage cap still applies underneath

func mediaSVGHandler(lib *medialibrary.Service, adminSvc auth.ScopeAwareChecker) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			httpx.MethodNotAllowed(w, r)
			return
		}
		// the same grant the GraphQL upload mutation wants - this is another door to one action
		if err := auth.RequirePermission(r.Context(), adminSvc, "media.manage"); err != nil {
			refuse(w, r, err)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, maxSVGUpload)
		if err := r.ParseMultipartForm(64 << 10); err != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				httpx.Refuse(w, r, http.StatusRequestEntityTooLarge, "MEDIA_FILE_TOO_LARGE", apperr.ClassValidation, "that SVG is over the 2 MB limit")
				return
			}
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.Invalid("expected a multipart upload"))
			return
		}
		defer removeUploadTempFiles(r)
		file, header, err := r.FormFile("file")
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.InvalidField("file", "no file in the upload"))
			return
		}
		defer file.Close()
		raw, err := io.ReadAll(file)
		if err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.Invalid("could not read the upload").Because(err))
			return
		}

		in, known := map[string]medialibrary.Visibility{"": medialibrary.Public, "public": medialibrary.Public, "private": medialibrary.Private}[r.FormValue("visibility")]
		if !known {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.InvalidField("visibility", "visibility must be public or private"))
			return
		}
		if err := medialibrary.RequireHalf(r.Context(), adminSvc, medialibrary.PermPrivateManage, in); err != nil {
			refuse(w, r, err)
			return
		}
		asset, err := lib.UploadSVG(r.Context(), medialibrary.UploadSVGInput{
			Path:       r.FormValue("path"),
			Visibility: in,
			Filename:   header.Filename,
			Data:       raw,
			Title:      strings.TrimSpace(r.FormValue("title")),
			AltText:    strings.TrimSpace(r.FormValue("altText")),
		})
		if err != nil {
			// a rejected SVG describes the uploader's own file, so the reason is safe to echo back
			if errors.Is(err, medialibrary.ErrInvalidMimeType) || errors.Is(err, media.ErrNotSVG) ||
				errors.Is(err, media.ErrSVGUnsanitized) || errors.Is(err, medialibrary.ErrFileTooLarge) {
				// The sentinel's code, with the sentence written for the person holding the file
				code, sentence := apperr.CodeOf(err), svgRejectionMessage(err)
				httpx.WriteError(w, r, http.StatusBadRequest, apperr.New(code, apperr.ClassValidation, sentence).Because(err)) //apperr:codes MEDIA_INVALID_MIME_TYPE MEDIA_NOT_SVG MEDIA_SVG_UNSAFE MEDIA_FILE_TOO_LARGE
				return
			}
			httpx.WriteError(w, r, http.StatusInternalServerError, err)
			return
		}
		httpx.WriteJSON(w, r, http.StatusOK, map[string]any{
			"id":  asset.ID.String(),
			"url": asset.URL,
		})
	})
}

func svgRejectionMessage(err error) string {
	switch {
	case errors.Is(err, medialibrary.ErrFileTooLarge):
		return "that SVG is too large"
	case errors.Is(err, media.ErrNotSVG):
		return "that file is not an SVG"
	default:
		return "that SVG could not be read - re-export it as plain SVG and try again"
	}
}
