package wiring

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
	"github.com/skeletg/skelet/apps/backend/core/internal/medialibrary"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// A rejected review's photo is out of the media store and has no address. A moderator still has to see what they
// rejected - and the grant that lets them is the one that lets them see the review, on the review's channel
func TestTheReviewMediaRouteAsksWhoMayViewTheReview(t *testing.T) {
	r := newReviewMediaRig(t)
	roles := newActorsRig(t)
	handler := reviewMediaHandler(r.lib, r.reviews, roles.admins, nil, nil)
	photo := mediatest.JPEG(8, 6)
	ctx := channel.WithChannel(context.Background(), &channel.Channel{ID: r.channelID, DefaultLocale: "en"})

	a := r.upload(reviewsOf(r.product), "front.jpg", "image/jpeg", photo)
	rev, err := r.submit(a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.reviews.RejectReview(ctx, rev.ID, auth.Actor{}, "no"); err != nil {
		t.Fatal(err)
	}
	if err := r.reviews.PlaceMedia(ctx, rev.ID); err != nil {
		t.Fatal(err)
	}
	// A file uploaded for a review that no review took
	loose := r.upload(reviewsOf(r.product), "loose.jpg", "image/jpeg", photo)
	if _, err := r.lib.AcceptStaged(r.ctx, medialibrary.AcceptInput{AssetID: loose.ID, Dir: reviewsOf(r.product)}); err != nil {
		t.Fatal(err)
	}

	get := func(as *admin.AdminUser, asset uuid.UUID) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, reviewMediaPath+asset.String(), nil)
		if as != nil {
			req = req.WithContext(auth.WithAdmin(req.Context(), &auth.Claims{AdminID: as.ID, Email: as.Email}))
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	here, elsewhere := r.channelID, roles.other
	onChannel := roles.admin(t, roles.role(t, viewOn(&here, "reviews.view")...))
	onAnother := roles.admin(t, roles.role(t, viewOn(&elsewhere, "reviews.view")...))
	everywhere := roles.admin(t, roles.role(t, viewOn(nil, "reviews.view")...))
	librarian := roles.admin(t, roles.role(t, viewOn(nil, "media.view", medialibrary.PermPrivateView)...))

	// The review's viewer holds nothing on the media library, and needs nothing there
	rec := get(&onChannel, a.ID)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), photo) {
		t.Fatalf("the channel's reviewer reading the rejected review's photo: %d with %d bytes, want the photo", rec.Code, rec.Body.Len())
	}
	h := rec.Header()
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" || h.Get("Cache-Control") != "private, no-store" || h.Get("Content-Type") != "image/jpeg" {
		t.Errorf("served with %v, want it typed, never sniffed, sandboxed and not kept", h)
	}
	if rec := get(&everywhere, a.ID); rec.Code != http.StatusOK {
		t.Errorf("an admin who views reviews on every channel: %d, want 200", rec.Code)
	}

	for name, tc := range map[string]struct {
		as    *admin.AdminUser
		asset uuid.UUID
		want  int
	}{
		"a reviewer of another channel":                     {&onAnother, a.ID, http.StatusForbidden},
		"an admin of the whole media library, private half": {&librarian, a.ID, http.StatusForbidden},
		"nobody": {nil, a.ID, http.StatusUnauthorized},
		"a reviewer asking for a file no review holds":       {&everywhere, loose.ID, http.StatusNotFound},
		"a reviewer asking for a file that does not exist":   {&everywhere, uuid.New(), http.StatusNotFound},
		"a reviewer of another channel, for a file not here": {&onAnother, loose.ID, http.StatusNotFound},
	} {
		rec := get(tc.as, tc.asset)
		if rec.Code != tc.want {
			t.Errorf("%s: %d, want %d", name, rec.Code, tc.want)
		}
		if bytes.Contains(rec.Body.Bytes(), photo[:16]) {
			t.Errorf("%s was sent the file", name)
		}
	}
}
