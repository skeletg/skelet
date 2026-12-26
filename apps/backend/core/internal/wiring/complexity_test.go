package wiring

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The cap is the storefront's primary guard against query bombs, so the setting may only ever raise it: a zero, a typo or an unreadable store must leave the gate where it ships
func TestFrontComplexityLimitNeverDropsBelowTheFloor(t *testing.T) {
	for _, c := range []struct {
		name string
		n    int64
		err  error
		want int
	}{
		{"raised", 450, nil, 450},
		{"at the floor", 300, nil, 300},
		{"lowered", 50, nil, 300},
		{"zero", 0, nil, 300},
		{"negative", -1, nil, 300},
		{"unreadable", 900, errors.New("db down"), 300},
	} {
		limit := complexityLimitFrom(func(context.Context) (int64, error) { return c.n, c.err }, time.Now)
		if got := limit.Func(context.Background(), nil); got != c.want {
			t.Errorf("%s: limit = %d, want %d", c.name, got, c.want)
		}
	}
}

// Read on every storefront request otherwise - and a change must still land without a restart
func TestFrontComplexityLimitRereadsAfterTheMemoExpires(t *testing.T) {
	clock := time.Now()
	value, reads := int64(400), 0
	limit := complexityLimitFrom(func(context.Context) (int64, error) { reads++; return value, nil }, func() time.Time { return clock })

	for range 3 {
		if got := limit.Func(context.Background(), nil); got != 400 {
			t.Fatalf("limit = %d, want 400", got)
		}
	}
	if reads != 1 {
		t.Fatalf("setting read %d times inside the memo window, want 1", reads)
	}
	value, clock = 600, clock.Add(frontComplexityMemoTTL+time.Second)
	if got := limit.Func(context.Background(), nil); got != 600 || reads != 2 {
		t.Fatalf("after expiry limit = %d with %d reads, want 600 and 2", got, reads)
	}
}
