package download

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

// The object storage a grant's file may live in - a file there is streamed, so its URL never reaches the buyer and the use cap holds
type FileStore interface {
	// The storage key behind a URL this store serves, false for anything hosted elsewhere
	KeyFor(url string) (string, bool)
	Open(ctx context.Context, key string) (body io.ReadCloser, size int64, contentType string, err error)
	OpenAsset(ctx context.Context, assetID uuid.UUID) (body io.ReadCloser, filename, contentType string, err error)
}

// Serves /download/<token>: one use per hit, a stored file streamed as an attachment, an external one redirected to
// files may be nil, and allow is the per-request rate gate
func (s *Service) Handler(files FileStore, allow func(*http.Request) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.URL.Path, "/download/")
		if token == "" || strings.Contains(token, "/") {
			httpx.NotFound(w, r)
			return
		}
		if allow != nil && !allow(r) {
			httpx.TooManyRequests(w, r)
			return
		}
		grant, err := s.Get(r.Context(), token)
		if err != nil {
			writeGrantError(w, r, err)
			return
		}
		if grant.AssetID != nil {
			s.serveSharedAsset(w, r, files, grant, token)
			return
		}
		var key string
		stored := false
		if files != nil {
			key, stored = files.KeyFor(grant.URL)
		}
		if !stored {
			if _, err := s.Consume(r.Context(), token); err != nil {
				writeGrantError(w, r, err)
				return
			}
			http.Redirect(w, r, grant.URL, http.StatusFound)
			return
		}
		// Opened before the use is spent, so a missing file doesn't cost the buyer one of their downloads
		body, size, contentType, err := files.Open(r.Context(), key)
		if err != nil {
			httpx.WriteError(w, r.WithContext(applog.With(r.Context(), "key", key, "grant_id", grant.ID)), http.StatusBadGateway, err)
			return
		}
		defer func() { _ = body.Close() }()
		if _, err := s.Consume(r.Context(), token); err != nil {
			writeGrantError(w, r, err)
			return
		}
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		h := w.Header()
		h.Set("Content-Type", contentType)
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(key)}))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "private, no-store")
		if size > 0 {
			h.Set("Content-Length", strconv.FormatInt(size, 10))
		}
		if _, err := io.Copy(w, body); err != nil {
			slog.WarnContext(r.Context(), "download: stream cut short", "grant_id", grant.ID, "err", err)
		}
	})
}

// Opened before the use is spent, as with a stored file, and never redirected: a private file has no address to send anyone to
func (s *Service) serveSharedAsset(w http.ResponseWriter, r *http.Request, files FileStore, grant Grant, token string) {
	if files == nil {
		httpx.WriteError(w, r.WithContext(applog.With(r.Context(), "grant_id", grant.ID)), http.StatusBadGateway, apperr.Unavailable("a shared file cannot be served: no file store is configured"))
		return
	}
	body, filename, contentType, err := files.OpenAsset(r.Context(), *grant.AssetID)
	if err != nil {
		httpx.WriteError(w, r.WithContext(applog.With(r.Context(), "asset_id", *grant.AssetID, "grant_id", grant.ID)), http.StatusBadGateway, err)
		return
	}
	defer func() { _ = body.Close() }()
	if _, err := s.Consume(r.Context(), token); err != nil {
		writeGrantError(w, r, err)
		return
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-store")
	if _, err := io.Copy(w, body); err != nil {
		slog.WarnContext(r.Context(), "download: stream cut short", "grant_id", grant.ID, "err", err)
	}
}

func writeGrantError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, r, http.StatusNotFound, err)
	case errors.Is(err, ErrExpired) || errors.Is(err, ErrLimitReached):
		httpx.WriteError(w, r, http.StatusGone, err)
	default:
		httpx.WriteError(w, r, http.StatusInternalServerError, err)
	}
}
