package wiring

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

// POST {"path": "<a file route, with its query>"} answers {"url": "<the same>&ticket=..."}, a link the admin's browser can
// open to save that file
const downloadTicketPath = "/api/admin/download-ticket"

const downloadTicketTTL = time.Minute

var ticketRoutes = []string{mediaFilePath, webformFilePath, dataJobsPath, dataTemplatePath}

func downloadTicketHandler(keys auth.AdminKeys) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			httpx.MethodNotAllowed(w, r)
			return
		}
		// A person's browser is what opens the link - a token's caller has its own way to the file
		claims, err := auth.RequireAdmin(r.Context())
		if err != nil {
			refuse(w, r, err)
			return
		}
		var in struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&in); err != nil {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.Invalid(`expected {"path": ...}`))
			return
		}
		target, err := url.Parse(in.Path)
		if err != nil || target.Scheme != "" || target.Host != "" || path.Clean(target.Path) != strings.TrimSuffix(target.Path, "/") || !ticketable(target.Path) {
			httpx.WriteError(w, r, http.StatusBadRequest, apperr.InvalidField("path", "that isn't a file the dashboard downloads"))
			return
		}
		ticket, err := auth.GenerateDownloadTicket(claims, target.Path, keys, downloadTicketTTL)
		if err != nil {
			httpx.WriteError(w, r, http.StatusInternalServerError, err)
			return
		}
		q := target.Query()
		q.Set("ticket", ticket)
		target.RawQuery = q.Encode()
		httpx.WriteJSON(w, r, http.StatusOK, map[string]string{"url": target.String()})
	}
}

func ticketable(p string) bool {
	for _, route := range ticketRoutes {
		under, isPrefix := strings.CutPrefix(p, route)
		if strings.HasSuffix(route, "/") && isPrefix && under != "" || p == route && !strings.HasSuffix(route, "/") {
			return true
		}
	}
	return false
}
