package boot

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"time"

	"go.uber.org/fx"

	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/ratelimit"
	"github.com/skeletg/skelet/apps/backend/core/signalsapi"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	"github.com/skeletg/skelet/apps/backend/signals/internal/beaconhttp"
	"github.com/skeletg/skelet/apps/backend/signals/internal/campaign"
	"github.com/skeletg/skelet/apps/backend/signals/internal/experiment"
	"github.com/skeletg/skelet/apps/backend/signals/internal/flow"
	"github.com/skeletg/skelet/apps/backend/signals/internal/geo"
	"github.com/skeletg/skelet/apps/backend/signals/internal/lens"
	"github.com/skeletg/skelet/apps/backend/signals/internal/segment"
	"github.com/skeletg/skelet/apps/backend/signals/internal/signalsboot"
)

// Beacon is the public surface both entrypoints mount - core proxies /t and /e here rather than
// serving them from a spine stack of its own
var Beacon = fx.Module("beacon", fx.Provide(newBeaconMux))

type beaconDeps struct {
	fx.In

	Config     Config
	Pool       SignalsPool
	Limits     LimitsValkey
	Geo        *geo.Resolver
	Stack      *signalsboot.Stack
	Lens       *lens.Service
	Experiment *experiment.Service
	Segment    *segment.Service
	Channels   *analytics.ChannelRoster
	Rollup     *analytics.TrafficRollup
	Flow       *flow.Service
	Campaign   *campaign.Service
}

// A check the probe runs in order, and the one line it answers when the check fails. A nil run is a datastore this process has none of
type healthCheck struct {
	body string
	run  func(context.Context) error
}

// healthz answers ok, or 503 with the first failing check's line. That body is the one an orchestrator reads, so it stays plain text; the cause,
// which names a datastore and often its host, goes to the log with the request's id
func healthz(checks ...healthCheck) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		for _, c := range checks {
			if c.run == nil {
				continue
			}
			if err := c.run(r.Context()); err != nil {
				slog.WarnContext(r.Context(), "health check failed", "check", c.body, "err", err)
				http.Error(w, c.body, http.StatusServiceUnavailable)
				return
			}
		}
		_, _ = w.Write([]byte("ok"))
	}
}

func newBeaconMux(d beaconDeps) *http.ServeMux {
	mux := http.NewServeMux()
	RegisterPprof(mux)
	mux.Handle("/t/", beaconhttp.Tracker(beaconhttp.TrackerOptions{
		Channels: d.Channels, Lens: d.Lens, Experiments: d.Experiment, Segments: d.Segment,
		Geo: d.Geo, Rollup: d.Rollup,
		Limiter: ratelimit.NewRedis(d.Limits.Client, RateLimitPerMin("INGEST_RATE_LIMIT_PER_MIN", 300), time.Minute),
		// Collect and replay are counted whether or not RATE_LIMIT_ENABLED is set, against signals/lens/ingest_rate_per_min
		IngestLimiter: ratelimit.NewRedis(d.Limits.Client, 0, time.Minute),
		IngestRate:    d.Lens.IngestRate,
		Customers:     d.Config.Customers,
	}))
	// The open pixel and click redirect every marketing mail carries, so the hit lands beside the send log it names
	mux.Handle("/e/", beaconhttp.Mail(beaconhttp.MailOptions{
		Campaigns: d.Campaign, Flows: d.Flow,
		Limiter: ratelimit.NewRedis(d.Limits.Client, RateLimitPerMin("TOKEN_RATE_LIMIT_PER_MIN", 60), time.Minute),
	}))
	mux.HandleFunc("/healthz", healthz(
		// Every datastore this process prunes and forwards against - a reachable engine alone read healthy while the work errored forever
		healthCheck{"signals db unavailable", d.Pool.PingContext},
		healthCheck{"clickhouse unavailable", d.Stack.CHPing},
		// Nil where this process doesn't drain the queue, or there is none
		healthCheck{"ingest queue not draining", func(context.Context) error { return d.Stack.Queue.Healthy() }},
	))
	return mux
}

// IngestFallback hands the commerce beacons to core, which has the subscriber graph they land in
var IngestFallback = fx.Module("ingestfallback", fx.Invoke(mountCommerceFallback))

func mountCommerceFallback(mux *http.ServeMux) error {
	raw := os.Getenv("INGEST_FALLBACK_URL")
	if raw == "" { // unset they 404 here, which the SDKs fail soft on
		slog.Warn("INGEST_FALLBACK_URL unset - the commerce beacons will 404 here, route them to the app", "paths", signalsapi.CommerceBeaconPaths)
		return nil
	}
	target, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("parse INGEST_FALLBACK_URL: %w", err)
	}
	proxy := auth.Relay(target)
	for _, p := range signalsapi.CommerceBeaconPaths {
		mux.Handle(p, proxy)
	}
	return nil
}
