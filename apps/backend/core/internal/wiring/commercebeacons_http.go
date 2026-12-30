package wiring

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/backinstock"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/signupform"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
	"github.com/skeletg/skelet/apps/backend/core/lib/ratelimit"
)

// Signup forms and "notify me when it's back" sit under /t so they ride the storefront's same-origin proxy, session cookie and all
// What they collect is commerce though - a lead, a consent record, a restock subscription

// The handlers behind signalsapi.CommerceBeaconPaths - the beacon tier forwards that list here, and
// a test holds this table to it
var commerceBeacons = []struct {
	path     string
	limitKey string // its own rate-limit bucket, like every /t endpoint
	handle   func(commerceBeaconDeps, http.ResponseWriter, *http.Request, uuid.UUID)
}{
	{"/t/back-in-stock", "bis", commerceBeaconDeps.backInStock},
	{"/t/forms", "forms", commerceBeaconDeps.activeForms},
	{"/t/forms/submit", "formsubmit", commerceBeaconDeps.submitForm},
}

type commerceBeaconDeps struct {
	Channels    *channel.Service
	BackInStock *backinstock.Service
	Forms       *signupform.Service
	Config      *config.Service
	Limiter     *ratelimit.RedisLimiter
	Customers   auth.CustomerVerifier
}

// Public and unauthenticated like the rest of /t - per-IP, per-endpoint rate limited, channel from the header
func registerCommerceBeacons(mux *http.ServeMux, d commerceBeaconDeps) {
	guard := func(limitKey string, h func(commerceBeaconDeps, http.ResponseWriter, *http.Request, uuid.UUID)) http.Handler {
		return channel.Middleware(d.Channels)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ch, ok := channel.FromContext(r.Context())
			if !ok || ch == nil {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if d.Limiter != nil && !d.Limiter.Allow(r.Context(), "ingest:"+limitKey+":"+auth.ClientIP(r)) { // an unconfigured limiter admits rather than refusing every shopper
				if r.Method == http.MethodGet {
					http.Error(w, "too many requests", http.StatusTooManyRequests)
				} else {
					w.WriteHeader(http.StatusNoContent)
				}
				return
			}
			h(d, w, r, ch.ID)
		}))
	}
	for _, b := range commerceBeacons {
		mux.Handle(b.path, guard(b.limitKey, b.handle))
	}
}

// "Notify me when it's back": public submit from the PDP, customer from the session cookie (else guest by email), best-effort 204
func (d commerceBeaconDeps) backInStock(w http.ResponseWriter, r *http.Request, channelID uuid.UUID) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var b struct {
		ProductID string `json:"productId"`
		Email     string `json:"email"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b); err == nil {
		if pid, perr := uuid.Parse(b.ProductID); perr == nil && strings.TrimSpace(b.Email) != "" {
			req := backinstock.Request{
				ChannelID: channelID, ProductID: pid, Email: b.Email,
				AnonID: auth.SanitizeAnonID(r.Header.Get(auth.AnonHeader)),
			}
			if cid := auth.VerifiedStorefrontCustomer(r, d.Customers, channelID); cid != uuid.Nil {
				req.CustomerID = &cid
			}
			// A refusal is the form's own doing and is not news; a request the shop lost is
			if err := d.BackInStock.Record(r.Context(), req); err != nil && !apperr.IsRefusal(err) {
				applog.Survived(r.Context(), err, "back-in-stock request not recorded", "channel_id", channelID, "product_id", pid)
			}
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// Active signup forms for the storefront widget - public-safe projection only (no target segment / consent internals)
func (d commerceBeaconDeps) activeForms(w http.ResponseWriter, r *http.Request, channelID uuid.UUID) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=60")
	if on := config.Bool(r.Context(), d.Config, "outreach/forms/enabled", config.DefaultScope); !on {
		httpx.WriteJSON(w, r, http.StatusOK, []any{}) // master switch off
		return
	}
	forms, ferr := d.Forms.Active(r.Context(), channelID)
	applog.Survived(r.Context(), ferr, "signup forms not read, the widget gets none", "channel_id", channelID)
	type pubForm struct {
		ID             string                   `json:"id"`
		Slug           string                   `json:"slug"`
		Type           string                   `json:"type"`
		Heading        string                   `json:"heading"`
		Body           string                   `json:"body"`
		ButtonLabel    string                   `json:"buttonLabel"`
		SuccessMessage string                   `json:"successMessage"`
		CollectName    bool                     `json:"collectName"`
		Display        signupform.DisplayConfig `json:"display"`
	}
	out := make([]pubForm, 0, len(forms))
	for _, f := range forms {
		out = append(out, pubForm{
			ID: f.ID.String(), Slug: f.Slug, Type: f.Type, Heading: f.Heading, Body: f.Body,
			ButtonLabel: f.ButtonLabel, SuccessMessage: f.SuccessMessage, CollectName: f.CollectName, Display: f.Display,
		})
	}
	httpx.WriteJSON(w, r, http.StatusOK, out)
}

// Records the lead and mails the double opt-in link - the contact, consent, segment and flow wait for the confirmation. Returns the success message
func (d commerceBeaconDeps) submitForm(w http.ResponseWriter, r *http.Request, channelID uuid.UUID) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if on := config.Bool(r.Context(), d.Config, "outreach/forms/enabled", config.DefaultScope); !on {
		w.WriteHeader(http.StatusNotFound) // the master switch hides the widget, so a direct post finds no form either
		return
	}
	var b struct {
		Form  string `json:"form"` // slug or id
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b); err != nil {
		httpx.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": "bad request"})
		return
	}
	msg, err := d.Forms.Submit(auth.WithRequest(r.Context(), r), channelID, b.Form, b.Email, b.Name) // the shopper's consent rides along to the lead
	if err != nil {
		// Only the shopper-facing sentinels get echoed - any other text would leak internals
		switch {
		case errors.Is(err, signupform.ErrEmailRequired), errors.Is(err, signupform.ErrEmailInvalid), errors.Is(err, signupform.ErrNameTooLong),
			errors.Is(err, signupform.ErrFormNotFound):
			httpx.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
		default:
			slog.ErrorContext(r.Context(), "signup form submit", "channel", channelID, "form", b.Form, "err", err)
			httpx.WriteJSON(w, r, http.StatusInternalServerError, map[string]string{"error": "could not submit right now"})
		}
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, map[string]string{"message": msg})
}
