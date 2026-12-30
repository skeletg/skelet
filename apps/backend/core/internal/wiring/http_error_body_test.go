package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
)

type refusal struct {
	Error struct {
		Code, Class, Message, Field string
		RequestID                   string `json:"request_id"`
	}
}

// refusalOf reads the one body every plain endpoint refuses with, and fails on anything else
func refusalOf(t *testing.T, name string, rec *httptest.ResponseRecorder) refusal {
	t.Helper()
	var got refusal
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("%s: answered as %q, want application/json: %s", name, ct, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Error.Code == "" || got.Error.Class == "" {
		t.Fatalf("%s: the body is not the error body: %s", name, rec.Body)
	}
	return got
}

type refusingLimiter struct{}

func (refusingLimiter) Allow(context.Context, string) bool { return false }

// autoSuppress answers the one setting the email-events route reads before it writes
type autoSuppress bool

func (a autoSuppress) GetBool(context.Context, string, config.Scope) (bool, error) {
	return bool(a), nil
}
func (autoSuppress) GetInt(context.Context, string, config.Scope) (int64, error) { return 0, nil }

type suppressionDown struct{}

func (suppressionDown) Suppress(context.Context, string, string, string) error {
	return errors.New("rpc error: code = Unavailable desc = dial tcp 10.0.0.7:9090")
}

func (suppressionDown) RecordSoftBounce(context.Context, string, string, int) (bool, int, error) {
	return false, 0, nil
}

// One row per kind of refusal a plain endpoint gives: the status it always had, and now a code and a class beside the sentence
func TestAPlainEndpointRefusesWithACodeAClassAndTheRequestsID(t *testing.T) {
	logs := applogtest.Capture(t)
	files, ids := newLibraryFiles()
	media := serveMediaFile(files.source())
	photo := mediaFilePath + ids["photo.jpg"].String()
	keys, _ := auth.NewAdminKeys("error-body-admin-secret-0123456789abcdef")
	admin := auth.WithAdmin(t.Context(), &auth.Claims{AdminID: uuid.New(), SessionID: uuid.New()})
	ticket := downloadTicketHandler(keys)
	forms := commerceBeaconDeps{Config: config.NewService(formsSwitchedOff{})}
	events := emailEventsHandler("tok", true, autoSuppress(true), suppressionDown{})
	unsub := unsubscribeHandler(verifyOnly("good"), &optOutLog{}, allowAll)

	for name, tc := range map[string]struct {
		h                    http.Handler
		method, target, body string
		ctx                  context.Context
		auth                 string
		status               int
		code, class, message string
		field                string
	}{
		"a write to a read-only route": {h: media, method: http.MethodPost, target: photo,
			status: http.StatusMethodNotAllowed, code: "METHOD_NOT_ALLOWED", class: "VALIDATION", message: "method not allowed"},
		"an id that is not one": {h: media, method: http.MethodGet, target: mediaFilePath + "nope",
			status: http.StatusBadRequest, code: "INVALID_INPUT", class: "VALIDATION", message: "invalid asset id"},
		"a width that is not one": {h: media, method: http.MethodGet, target: photo + "?w=wide",
			status: http.StatusBadRequest, code: "INVALID_INPUT", class: "VALIDATION", message: "w must be a width in pixels", field: "w"},
		"a file that is not there": {h: media, method: http.MethodGet, target: mediaFilePath + uuid.NewString(),
			status: http.StatusNotFound, code: "MEDIA_ASSET_NOT_FOUND", class: "NOT_FOUND"},
		"a file with no smaller copy": {h: media, method: http.MethodGet, target: mediaFilePath + ids["contract.pdf"].String() + "?w=640",
			status: http.StatusUnsupportedMediaType, code: "MEDIA_NOT_RESIZABLE", class: "VALIDATION", message: "that file has no smaller copy"},
		"no session": {h: ticket, method: http.MethodPost, target: downloadTicketPath, body: `{"path":"` + photo + `"}`,
			status: http.StatusUnauthorized, code: "UNAUTHENTICATED", class: "UNAUTHENTICATED"},
		"a ticket for a route that hands out no files": {h: ticket, method: http.MethodPost, target: downloadTicketPath, body: `{"path":"/api/admin/graphql"}`, ctx: admin,
			status: http.StatusBadRequest, code: "INVALID_INPUT", class: "VALIDATION", message: "that isn't a file the dashboard downloads", field: "path"},
		"a form that is switched off": {h: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forms.submitForm(w, r, uuid.New()) }),
			method: http.MethodPost, target: "/t/forms/submit", body: `{"form":"news","email":"a@b.test"}`,
			status: http.StatusNotFound, code: "NOT_FOUND", class: "NOT_FOUND", message: "not found"},
		"a provider with the wrong token": {h: events, method: http.MethodPost, target: "/webhooks/email/events", body: `{}`, auth: "Bearer nope",
			status: http.StatusUnauthorized, code: "UNAUTHENTICATED", class: "UNAUTHENTICATED", message: "unauthorized"},
		"a GET where the provider posts": {h: events, method: http.MethodGet, target: "/webhooks/email/events",
			status: http.StatusMethodNotAllowed, code: "METHOD_NOT_ALLOWED", class: "VALIDATION"},
		"a DELETE on the unsubscribe page": {h: unsub, method: http.MethodDelete, target: unsubscribePath + "good",
			status: http.StatusMethodNotAllowed, code: "METHOD_NOT_ALLOWED", class: "VALIDATION"},
	} {
		ctx := tc.ctx
		if ctx == nil {
			ctx = t.Context()
		}
		id := "req-" + uuid.NewString()[:8]
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body)).WithContext(applog.WithRequestID(ctx, id))
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		rec := httptest.NewRecorder()
		tc.h.ServeHTTP(rec, req)

		got := refusalOf(t, name, rec).Error
		if rec.Code != tc.status || got.Code != tc.code || got.Class != tc.class || got.Field != tc.field || got.RequestID != id {
			t.Errorf("%s: %d %s, want %d %s/%s field %q under request %s", name, rec.Code, rec.Body, tc.status, tc.code, tc.class, tc.field, id)
		}
		if tc.message != "" && got.Message != tc.message {
			t.Errorf("%s: says %q, want %q", name, got.Message, tc.message)
		}
		var lines []applogtest.Record
		for _, l := range logs.Named("http error") {
			if l.Text("request_id") == id {
				lines = append(lines, l)
			}
		}
		if len(lines) != 1 || lines[0].Level != slog.LevelWarn || lines[0].Text("code") != tc.code || lines[0].Text("status") != strconv.Itoa(tc.status) {
			t.Errorf("%s: want one Warn line with the status, the code and the request's id, logged:\n%s", name, logs)
		}
	}
}

// A fault keeps what went wrong for the log: the caller gets the code, the class and an id to quote
func TestAPlainEndpointKeepsAFaultToTheLog(t *testing.T) {
	files, ids := newLibraryFiles()
	files.fail = errors.New("dial tcp 10.0.0.9:9000: connect: connection refused")
	events := emailEventsHandler("tok", true, autoSuppress(true), suppressionDown{})

	for name, tc := range map[string]struct {
		h              http.Handler
		method, target string
		body, auth     string
		status         int
		leak           string
	}{
		"storage down": {h: serveMediaFile(files.source()), method: http.MethodGet, target: mediaFilePath + ids["photo.jpg"].String(),
			status: http.StatusBadGateway, leak: "dial tcp"},
		"the suppression list out of reach": {h: events, method: http.MethodPost, target: "/webhooks/email/events",
			body: `{"type":"complaint","email":"a@b.test"}`, auth: "Bearer tok", status: http.StatusServiceUnavailable, leak: "10.0.0.7"},
	} {
		logs := applogtest.Capture(t)
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body)).WithContext(applog.WithRequestID(t.Context(), "req-fault"))
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		rec := httptest.NewRecorder()
		tc.h.ServeHTTP(rec, req)

		got := refusalOf(t, name, rec).Error
		if rec.Code != tc.status || got.Code != "INTERNAL" || got.Class != "INTERNAL" || got.Message != "internal error" || got.RequestID != "req-fault" {
			t.Errorf("%s: %d %s, want %d INTERNAL with nothing of the cause", name, rec.Code, rec.Body, tc.status)
		}
		if strings.Contains(rec.Body.String(), tc.leak) {
			t.Errorf("%s: the cause reached the caller: %s", name, rec.Body)
		}
		lines := logs.Named("http error")
		if len(lines) != 1 || lines[0].Level != slog.LevelError || !strings.Contains(lines[0].Text("err"), tc.leak) || lines[0].Text("request_id") != "req-fault" {
			t.Errorf("%s: want one Error line holding the cause, logged:\n%s", name, logs)
		}
	}
}

// The front surface's own limiter answers before gqlgen does, so it has to speak GraphQL: a client reads errors[0] the way it reads any other
func TestARateLimitedStorefrontRequestIsAnsweredAsAGraphQLError(t *testing.T) {
	logs := applogtest.Capture(t)
	reached := false
	h := frontRateLimit(refusingLimiter{}, auth.ServiceKeys{})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	req := httptest.NewRequest(http.MethodPost, "/api/front/graphql", strings.NewReader(`{"query":"{ __typename }"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req.WithContext(applog.WithRequestID(req.Context(), "req-limited")))

	var body struct {
		Errors []struct {
			Message    string
			Extensions struct {
				Code, Class string
				RequestID   string `json:"request_id"`
			}
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Errors) != 1 {
		t.Fatalf("not one GraphQL error: %s", rec.Body)
	}
	e := body.Errors[0]
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" || e.Message == "" ||
		e.Extensions.Code != "RATE_LIMITED" || e.Extensions.Class != "TOO_MANY_REQUESTS" || e.Extensions.RequestID != "req-limited" {
		t.Errorf("got %d Retry-After %q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
	if reached {
		t.Error("the refused request still reached the schema")
	}
	// The limiter working is not an event: a line per request turned away is the flood it is there to stop
	if n := len(logs.Records()); n != 0 {
		t.Errorf("a rate-limited request wrote %d log lines:\n%s", n, logs)
	}
}
