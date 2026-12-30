package applog_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
)

func TestAnErrorTheCodeCarriesOnWithoutIsLoggedWithItsRecord(t *testing.T) {
	log := applogtest.Capture(t)
	ctx := applog.WithRequestID(t.Context(), "req-7")

	applog.Survived(ctx, errors.New("connection refused"), "cart lines keep the names they were added with", "cart_id", "c-1")

	recs := log.Named("cart lines keep the names they were added with")
	if len(recs) != 1 {
		t.Fatalf("want one line, got:\n%s", log)
	}
	r := recs[0]
	if r.Level != slog.LevelWarn || r.Text("cart_id") != "c-1" || r.Text("err") != "connection refused" || r.Text("request_id") != "req-7" {
		t.Fatalf("the line does not say what failed, for which record, in which request: %+v", r)
	}
}

func TestNothingIsLoggedForACallThatWorkedOrARequestThatWasCancelled(t *testing.T) {
	log := applogtest.Capture(t)

	applog.Survived(t.Context(), nil, "worked")
	applog.Survived(t.Context(), fmt.Errorf("read products: %w", context.Canceled), "the shopper left")

	if got := log.Records(); len(got) != 0 {
		t.Fatalf("want no lines, got:\n%s", log)
	}
}

func TestAThrottleLetsOneKeyThroughOncePerWindow(t *testing.T) {
	th := applog.NewThrottle(time.Hour, 2)
	if !th.First("a") || th.First("a") {
		t.Fatal("the first turn of a key goes through, and the second within the window does not")
	}
	if !th.First("b") {
		t.Fatal("another key has its own turn")
	}
	// Past what it keeps, the memory starts over: a line is repeated, and none is lost
	if !th.First("c") || !th.First("a") {
		t.Fatal("a throttle that is full forgets, it does not go quiet")
	}

	short := applog.NewThrottle(time.Millisecond, 2)
	short.First("a")
	time.Sleep(5 * time.Millisecond)
	if !short.First("a") {
		t.Fatal("a key goes through again once its window has passed")
	}
}
