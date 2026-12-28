package promotion

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

var nowFunc = time.Now // test seam for the engine's validity-window checks

func NowFunc() time.Time { return nowFunc() } // conditions read the request-time clock here; tests patch nowFunc, so engine-level overrides reach them too

// Pins the clock and returns the restore func - for condition tests in other packages, which can't reach nowFunc directly
// Never call from production paths
func PinNowForTest(at time.Time) func() {
	prev := nowFunc
	nowFunc = func() time.Time { return at }
	return func() { nowFunc = prev }
}

// The IANA timezone a channel keeps its clock in, "" when it has none on record
type ChannelTimezone func(ctx context.Context, channelID uuid.UUID) string

type channelTimezoneCtxKey struct{}

// Carries the evaluating channel's timezone down to the conditions that read a clock - a schedule that names no timezone of its
// own runs in it. It rides the context, beside the registry, so neither the Environment nor the plugin SDK grows a method for it
func WithChannelTimezone(ctx context.Context, tz string) context.Context {
	if tz == "" {
		return ctx
	}
	return withChannelTimezoneLookup(ctx, func() string { return tz })
}

// The same, with the timezone still to be read: the lookup runs when a condition first asks and once at most. Few rules ask, and
// a listing reads its badges once per card
func withChannelTimezoneLookup(ctx context.Context, lookup func() string) context.Context {
	return context.WithValue(ctx, channelTimezoneCtxKey{}, sync.OnceValue(lookup))
}

// The channel's timezone for this evaluation - "" outside one, for a rule read with no channel, or when the channel has none
func ChannelTimezoneFrom(ctx context.Context) string {
	if lookup, ok := ctx.Value(channelTimezoneCtxKey{}).(func() string); ok {
		return lookup()
	}
	return ""
}
