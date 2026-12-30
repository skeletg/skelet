package httpx_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/core/lib/httpx"
)

type answered struct {
	Error struct {
		Code      string  `json:"code"`
		Class     string  `json:"class"`
		Message   string  `json:"message"`
		RequestID string  `json:"request_id"`
		Field     *string `json:"field"`
	} `json:"error"`
}

func answer(t *testing.T, write func(http.ResponseWriter, *http.Request)) (*httptest.ResponseRecorder, answered) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/admin/import", nil)
	write(rec, req.WithContext(applog.WithRequestID(req.Context(), "req-42")))
	var body answered
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("the body is not JSON: %v\n%s", err, rec.Body)
	}
	return rec, body
}

var errStockShort = errors.New("not enough stock")

func init() {
	apperr.RegisterSentinel(errStockShort, "STOCK_SHORT", apperr.ClassConflict)
}

func TestARefusalIsAnsweredAsWrittenWithItsCodeClassAndRequestID(t *testing.T) {
	log := applogtest.Capture(t)

	rec, body := answer(t, func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, http.StatusConflict, fmt.Errorf("reserve: %w", errStockShort))
	})

	if rec.Code != http.StatusConflict || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status %d, content type %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	e := body.Error
	if e.Code != "STOCK_SHORT" || e.Class != "CONFLICT" || e.Message != "reserve: not enough stock" || e.RequestID != "req-42" || e.Field != nil {
		t.Fatalf("body: %s", rec.Body)
	}
	lines := log.Named("http error")
	if len(lines) != 1 {
		t.Fatalf("want one line, got:\n%s", log)
	}
	l := lines[0]
	if l.Level != slog.LevelWarn || l.Text("code") != "STOCK_SHORT" || l.Text("class") != "CONFLICT" || l.Text("status") != "409" ||
		l.Text("path") != "/api/admin/import" || l.Text("method") != "POST" || l.Text("request_id") != "req-42" || l.Text("caller_kind") != "anonymous" {
		t.Fatalf("log line: %+v", l)
	}
}

func TestAFaultIsAnsweredInternalErrorAndItsCauseIsLoggedAtError(t *testing.T) {
	for name, err := range map[string]error{
		"unclassified": errors.New("pq: connection refused"),
		"internal":     apperr.Internal("row vanished").Because(errors.New("pq: deadlock detected")),
		"unavailable":  apperr.Unavailable("object storage is not configured"),
	} {
		t.Run(name, func(t *testing.T) {
			log := applogtest.Capture(t)

			rec, body := answer(t, func(w http.ResponseWriter, r *http.Request) {
				httpx.WriteError(w, r, http.StatusInternalServerError, err)
			})

			if body.Error.Message != "internal error" || strings.Contains(rec.Body.String(), "pq:") || strings.Contains(rec.Body.String(), "storage") {
				t.Fatalf("the cause reached the caller: %s", rec.Body)
			}
			if body.Error.RequestID != "req-42" || body.Error.Code == "" || (body.Error.Class != "INTERNAL" && body.Error.Class != "UNAVAILABLE") {
				t.Fatalf("body: %s", rec.Body)
			}
			lines := log.Named("http error")
			if len(lines) != 1 || lines[0].Level != slog.LevelError || !strings.Contains(lines[0].Text("err"), apperr.Describe(err)) {
				t.Fatalf("the cause is not logged once at Error:\n%s", log)
			}
		})
	}
}

func TestAnErrorNobodyClassifiedIsInternal(t *testing.T) {
	applogtest.Capture(t)
	_, body := answer(t, func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, http.StatusBadGateway, errors.New("boom"))
	})
	if body.Error.Code != "INTERNAL" || body.Error.Class != "INTERNAL" {
		t.Fatalf("got %+v", body.Error)
	}
}

func TestAClassWithNoCodeAnswersItsClassAsTheCode(t *testing.T) {
	applogtest.Capture(t)
	_, body := answer(t, func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, http.StatusForbidden, apperr.WrapClass(errors.New("not yours"), apperr.ClassForbidden, ""))
	})
	if body.Error.Code != "FORBIDDEN" || body.Error.Class != "FORBIDDEN" || body.Error.Message != "not yours" {
		t.Fatalf("got %+v", body.Error)
	}
}

func TestAnUnmappedMissIsNotFound(t *testing.T) {
	applogtest.Capture(t)
	_, body := answer(t, func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, http.StatusNotFound, fmt.Errorf("load file: %w", sql.ErrNoRows))
	})
	if body.Error.Class != "NOT_FOUND" || body.Error.Code != "NOT_FOUND" {
		t.Fatalf("got %+v", body.Error)
	}
}

func TestTheFieldAtFaultIsAnswered(t *testing.T) {
	applogtest.Capture(t)
	_, body := answer(t, func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteError(w, r, http.StatusBadRequest, apperr.InvalidField("format", "format must be csv or jsonl"))
	})
	if body.Error.Field == nil || *body.Error.Field != "format" || body.Error.Code != "INVALID_INPUT" || body.Error.Class != "VALIDATION" {
		t.Fatalf("got %+v", body.Error)
	}
}

func TestRefuseAnswersTheSameBodyFromACodeAClassAndASentence(t *testing.T) {
	log := applogtest.Capture(t)

	rec, body := answer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "12345") // sized for the answer the handler meant to give
		httpx.Refuse(w, r, http.StatusRequestEntityTooLarge, "BODY_TOO_LARGE", apperr.ClassValidation, "the upload is larger than 10 MB")
	})

	if rec.Code != http.StatusRequestEntityTooLarge || rec.Header().Get("Content-Length") == "12345" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
	}
	if body.Error.Code != "BODY_TOO_LARGE" || body.Error.Class != "VALIDATION" || body.Error.Message != "the upload is larger than 10 MB" || body.Error.RequestID != "req-42" {
		t.Fatalf("body: %s", rec.Body)
	}
	lines := log.Named("http error")
	if len(lines) != 1 || lines[0].Level != slog.LevelWarn || !strings.HasPrefix(lines[0].Text("origin"), "errors_test.go:") {
		t.Fatalf("want one Warn line whose origin is the handler that refused, got:\n%s", log)
	}
}

// A panic before the request id middleware ran leaves the scope without one; the header, when something set it, is the id the caller sees
func TestTheRequestIDFallsBackToTheResponseHeader(t *testing.T) {
	applogtest.Capture(t)
	rec := httptest.NewRecorder()
	rec.Header().Set(httpx.HeaderRequestID, "from-header")
	httpx.WriteError(rec, httptest.NewRequest(http.MethodGet, "/x", nil), http.StatusInternalServerError, errors.New("boom"))
	var body answered
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Error.RequestID != "from-header" {
		t.Fatalf("body: %s (%v)", rec.Body, err)
	}
}

func TestARecoveredPanicIsAnsweredThroughTheSameWriter(t *testing.T) {
	log := applogtest.Capture(t)
	// The order the server wires them in: Recover outside, so the id RequestID chose is on the response and not on Recover's own context
	h := httpx.Recover(httpx.RequestID(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("nil map") })))
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/export", nil))

	var body answered
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("the body is not JSON: %v\n%s", err, rec.Body)
	}
	e := body.Error
	if rec.Code != http.StatusInternalServerError || e.Code != "INTERNAL" || e.Class != "INTERNAL" || e.Message != "internal error" ||
		e.RequestID == "" || e.RequestID != rec.Header().Get(httpx.HeaderRequestID) {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "nil map") {
		t.Fatalf("the panic value reached the caller: %s", rec.Body)
	}
	panics := log.Named("http panic recovered")
	if len(panics) != 1 || panics[0].Level != slog.LevelError || panics[0].Text("stack") == "" || panics[0].Text("request_id") != e.RequestID {
		t.Fatalf("want the panic logged once at Error with its stack, under the id the caller was answered with, got:\n%s", log)
	}
	if n := len(log.At(slog.LevelError)); n != 1 {
		t.Fatalf("a panic is one Error line, got %d:\n%s", n, log)
	}
}

// answerOn is answer with the request's context shaped by the test: out of time, or closed by its caller
func answerOn(t *testing.T, shape func(context.Context) context.Context, err error) (*httptest.ResponseRecorder, answered) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/admin/export/7", nil)
	req = req.WithContext(shape(applog.WithRequestID(req.Context(), "req-42")))
	httpx.WriteError(rec, req, http.StatusInternalServerError, err)
	var body answered
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("the body is not JSON: %v\n%s", err, rec.Body)
	}
	return rec, body
}

// The plain endpoints read an error the way GraphQL does: a deadline that passed is a TIMEOUT whatever wrapped it, with the status the handler chose
func TestARequestOutOfTimeIsATimeoutOnAPlainEndpointToo(t *testing.T) {
	log := applogtest.Capture(t)
	expired := func(ctx context.Context) context.Context {
		ctx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
		t.Cleanup(cancel)
		return ctx
	}
	rec, body := answerOn(t, expired, apperr.WrapClass(errors.New("pq: canceling statement due to user request"), apperr.ClassInternal, "datajob.Service.Export"))
	if rec.Code != http.StatusInternalServerError || body.Error.Code != "TIMEOUT" || body.Error.Class != "UNAVAILABLE" || body.Error.Message != "internal error" {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body)
	}
	recs := log.Named("http error")
	if len(recs) != 1 || recs[0].Level != slog.LevelError || recs[0].Text("code") != "TIMEOUT" || recs[0].Text("op") != "datajob.Service.Export" {
		t.Fatalf("logged %s", log)
	}
	if !strings.Contains(recs[0].Text("err"), "the request took too long (cause: ") || !strings.Contains(recs[0].Text("err"), "canceling statement") {
		t.Errorf("err = %q, want the sentence and what it was said of", recs[0].Text("err"))
	}
}

// A download its reader closed is not an incident
func TestACallerWhoLeftIsOneInfoLineOnAPlainEndpoint(t *testing.T) {
	log := applogtest.Capture(t)
	gone := func(ctx context.Context) context.Context {
		ctx, cancel := context.WithCancel(ctx)
		cancel()
		return ctx
	}
	_, body := answerOn(t, gone, fmt.Errorf("stream export: %w", context.Canceled))
	if body.Error.Code != "REQUEST_CANCELLED" || body.Error.Class != "UNAVAILABLE" {
		t.Errorf("body %+v", body.Error)
	}
	recs := log.Named("request abandoned")
	if len(recs) != 1 || recs[0].Level != slog.LevelInfo || recs[0].Text("request_id") != "req-42" || recs[0].Text("path") != "/api/admin/export/7" {
		t.Errorf("logged %s", log)
	}
	if len(log.Named("http error")) != 0 || len(log.At(slog.LevelError)) != 0 {
		t.Errorf("a caller who left raised an error line: %s", log)
	}
}

func TestAnOutageNamesItsDependencyOnAPlainEndpoint(t *testing.T) {
	log := applogtest.Capture(t)
	same := func(ctx context.Context) context.Context { return ctx }
	out := apperr.Outage(apperr.DepStorage, "GetObject", errors.New("dial tcp 10.0.0.9:9000: connect: connection refused"))
	rec, body := answerOn(t, same, apperr.WrapClass(out, apperr.ClassInternal, "media.Service.Open"))
	if body.Error.Code != "STORAGE_UNAVAILABLE" || body.Error.Class != "UNAVAILABLE" || body.Error.Message != "internal error" {
		t.Fatalf("body %s", rec.Body)
	}
	recs := log.Named("http error")
	if len(recs) != 1 || recs[0].Text("dependency") != "storage" || recs[0].Text("op") != "media.Service.Open" || !strings.Contains(recs[0].Text("err"), "connection refused") {
		t.Errorf("logged %s", log)
	}
}
