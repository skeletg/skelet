package shop

import (
	"net/http"

	xerr "github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

// A handler's refusal names its code and class at the call, so the call is where the scan reads them
func upload(w http.ResponseWriter, r *http.Request) {
	httpx.Refuse(w, r, http.StatusRequestEntityTooLarge, "SHOP_UPLOAD_TOO_LARGE", xerr.ClassValidation, "the upload is too large")
}
