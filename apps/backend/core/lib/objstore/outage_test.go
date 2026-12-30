package objstore

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A store on endpoint, with the SDK's own retries switched off so a failure is answered at once
func storeAt(t *testing.T, endpoint string) Storage {
	t.Helper()
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	store, err := New(context.Background(), Config{
		Bucket: "test-bucket", Region: "us-east-1", InternalEndpoint: endpoint, UsePathStyle: true,
		AccessKeyID: "test-key", SecretAccessKey: "test-secret-at-least-16",
	})
	if err != nil {
		t.Fatalf("objstore.New: %v", err)
	}
	return store
}

func answering(t *testing.T, status int, code string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(status)
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><Error><Code>%s</Code><Message>the store's words</Message></Error>`, code)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func isStorageOutage(t *testing.T, name string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s: answered", name)
	}
	v := apperr.Resolve(context.Background(), fmt.Errorf("load invoice: %w", err))
	if v.Code != "STORAGE_UNAVAILABLE" || v.Class != apperr.ClassUnavailable || v.Dependency != apperr.DepStorage {
		t.Fatalf("%s: resolved to %s/%v (dependency %q): %v", name, v.Code, v.Class, v.Dependency, err)
	}
	if v.Err.ErrorExtensions()["retryable"] != true {
		t.Errorf("%s: the outage is not marked retryable", name)
	}
	if !strings.HasPrefix(v.Err.Op, "media: ") {
		t.Errorf("%s: the call is named %q", name, v.Err.Op)
	}
}

// Every way the store is asked says so when it could not be reached
func TestAStoreThatCannotBeReachedIsAStorageOutage(t *testing.T) {
	store := storeAt(t, "http://127.0.0.1:1")
	ctx := context.Background()

	_, _, _, err := store.Head(ctx, "a/key")
	isStorageOutage(t, "head", err)
	_, err = store.GetBytes(ctx, "a/key")
	isStorageOutage(t, "get bytes", err)
	_, _, err = store.GetBytesTyped(ctx, "a/key")
	isStorageOutage(t, "get bytes typed", err)
	_, err = store.GetStream(ctx, "a/key")
	isStorageOutage(t, "get stream", err)
	isStorageOutage(t, "put bytes", store.PutBytes(ctx, "a/key", []byte("x"), ""))
	isStorageOutage(t, "put empty", store.PutEmptyObject(ctx, "a/key"))
	isStorageOutage(t, "delete", store.Delete(ctx, "a/key"))
	isStorageOutage(t, "copy", store.Copy(ctx, "a/key", "b/key"))
	_, err = store.ListObjects(ctx, "a/")
	isStorageOutage(t, "list objects", err)
	_, err = store.ListPrefix(ctx, "a/")
	isStorageOutage(t, "list prefix", err)
	_, err = store.ListImmediatePrefixes(ctx, "a/")
	isStorageOutage(t, "list immediate prefixes", err)
	_, _, err = store.ListDirectoryContents(ctx, "a/")
	isStorageOutage(t, "list directory contents", err)
	isStorageOutage(t, "upload stream", store.UploadStream(ctx, "a/key", "", strings.NewReader("x")))
}

// A store that answers 500 or above, or asks its callers to slow down, is down too
func TestAStoreThatAnswersItCannotServeIsAStorageOutage(t *testing.T) {
	for name, endpoint := range map[string]string{
		"a 503":           answering(t, http.StatusServiceUnavailable, "ServiceUnavailable"),
		"a 500":           answering(t, http.StatusInternalServerError, "InternalError"),
		"asked to slow":   answering(t, http.StatusServiceUnavailable, "SlowDown"),
		"throttled, 400s": answering(t, http.StatusTooManyRequests, "Throttling"),
	} {
		_, err := storeAt(t, endpoint).GetBytes(context.Background(), "a/key")
		isStorageOutage(t, name, err)
	}
}

// What a working store answers is not an outage: a key that is not there, a request it denies, one it cannot read
func TestWhatAWorkingStoreAnswersIsNotAnOutage(t *testing.T) {
	ctx := context.Background()

	missing := storeAt(t, answering(t, http.StatusNotFound, "NoSuchKey"))
	if _, _, found, err := missing.Head(ctx, "a/key"); found || err != nil {
		t.Errorf("head of a missing key answered %v, %v", found, err)
	}
	_, err := missing.GetBytes(ctx, "a/key")
	if !errors.Is(err, ErrObjectNotFound) || apperr.CodeOf(err) != "OBJECT_MISSING" {
		t.Errorf("a missing key answered %v", err)
	}

	for name, endpoint := range map[string]string{
		"denied":      answering(t, http.StatusForbidden, "AccessDenied"),
		"bad request": answering(t, http.StatusBadRequest, "InvalidArgument"),
	} {
		_, err := storeAt(t, endpoint).GetBytes(ctx, "a/key")
		if err == nil {
			t.Fatalf("%s: answered", name)
		}
		if dep, named := apperr.DependencyOf(err); named {
			t.Errorf("%s: named an outage of %q", name, dep)
		}
		if !strings.HasPrefix(err.Error(), "media: get bytes: ") || !strings.Contains(err.Error(), "the store's words") {
			t.Errorf("%s: the error no longer reads as it did: %v", name, err)
		}
	}
}

// A request that has ended is not the store's fault
func TestACallCutByItsContextIsNotAStorageOutage(t *testing.T) {
	store := storeAt(t, "http://127.0.0.1:1")
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	_, err := store.GetBytes(ctx, "a/key")
	if err == nil {
		t.Fatal("answered")
	}
	if dep, named := apperr.DependencyOf(err); named {
		t.Errorf("named an outage of %q on an expired context", dep)
	}
	if v := apperr.Resolve(ctx, err); v.Code != apperr.CodeTimeout {
		t.Errorf("resolved to %s, want TIMEOUT", v.Code)
	}
}

// An object whose body stops halfway: the store answered, then went away
func TestABodyThatBreaksHalfwayIsAStorageOutage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("only this much"))
		if hj, ok := w.(http.Hijacker); ok {
			if conn, _, err := hj.Hijack(); err == nil {
				_ = conn.Close()
			}
		}
	}))
	t.Cleanup(srv.Close)
	_, err := storeAt(t, srv.URL).GetBytes(context.Background(), "a/key")
	isStorageOutage(t, "a broken body", err)
}
