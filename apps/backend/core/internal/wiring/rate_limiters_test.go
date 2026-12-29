package wiring

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/ratelimit"
)

func admitted(allow func() bool, tries int) int {
	for i := range tries {
		if !allow() {
			return i
		}
	}
	return tries
}

// The upload limiter is the one budget that does not wait for RATE_LIMIT_ENABLED. The others still do: off by default,
// and at their own rates once it is set
func TestOnlyTheUploadLimiterIgnoresTheRateLimitSwitch(t *testing.T) {
	ctx := context.Background()
	perMinute := func(rl RateLimiters) map[string]ratelimit.Limiter {
		return map[string]ratelimit.Limiter{"general": rl.General, "auth": rl.Auth, "front": rl.Front, "checkout": rl.Checkout}
	}
	uploads := func(rl RateLimiters) int {
		lim, ok := rl.Uploads.(interface {
			AllowN(context.Context, string, int) bool
		})
		if !ok {
			t.Fatal("the upload limiter takes no per-call rate")
		}
		return admitted(func() bool { return lim.AllowN(ctx, "upload:web_form:shop:203.0.113.5", 30) }, 1000)
	}

	t.Setenv("RATE_LIMIT_ENABLED", "")
	off := newRateLimiters(LimitsRedis{})
	for name, lim := range perMinute(off) {
		if n := admitted(func() bool { return lim.Allow(ctx, "op:203.0.113.5") }, 1000); n != 1000 {
			t.Errorf("with rate limiting off the %s budget refused request %d", name, n+1)
		}
	}
	if n := uploads(off); n != 30 {
		t.Errorf("with rate limiting off the upload limiter admitted %d of a budget of 30", n)
	}

	t.Setenv("RATE_LIMIT_ENABLED", "true")
	on := newRateLimiters(LimitsRedis{})
	want := map[string]int{"general": 30, "auth": 10, "front": 600, "checkout": 120}
	for name, lim := range perMinute(on) {
		if n := admitted(func() bool { return lim.Allow(ctx, "op:203.0.113.5") }, 1000); n != want[name] {
			t.Errorf("with rate limiting on the %s budget admitted %d, want %d", name, n, want[name])
		}
	}
	if n := uploads(on); n != 30 {
		t.Errorf("with rate limiting on the upload limiter admitted %d of a budget of 30", n)
	}
}
