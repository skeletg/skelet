// Package signalsboot builds the spine stack - the ClickHouse engine, the ingest queue wrapped over it last, the Recorder on top -
// and holds the maintenance job bodies and the settings store, which the composition root and the contract handlers both use
package signalsboot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics/spinech"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics/spinequeue"
	"github.com/skeletg/skelet/apps/backend/signals/internal/archivefile"
	signalsdb "github.com/skeletg/skelet/apps/backend/signals/internal/db/sqlc"
)

// Settings is the slice of the store's settings the retention and trait bodies read, declared here so the package depends on the shape rather than on whoever holds them
// A nil channel asks for the store-wide value
type Settings interface {
	Int(ctx context.Context, path string, channelID *uuid.UUID) (int64, error)
	String(ctx context.Context, path string, channelID *uuid.UUID) (string, error)
}

// Options carries the per-binary database handles - everything env-shaped (SIGNALS_CH_URL, SIGNALS_QUEUE_URL) is read here
// No switch here - SIGNALS_ENABLED is core's, a deployed suite is on
type Options struct {
	Queries   *signalsdb.Queries // the signals database
	WrapQueue bool               // producers wrap appends in the JetStream publisher (on disk before the request returns); the worker leaves the spine bare and CONSUMES the stream
	// Where retention archives aged data before deleting it - nil leaves the sweep with no sink, which fails it closed
	ArchiveStore  archivefile.ObjectStore
	ArchivePrefix string
}

type Stack struct {
	Recorder *analytics.Recorder
	Roster   *analytics.Roster
	Traits   *analytics.TraitCompute
	Spine    *spinech.Store              // the engine itself, under whatever the recorder wraps it in
	Queue    *spinequeue.Queue           // non-nil when SIGNALS_QUEUE_URL is set
	CHPing   func(context.Context) error // the spine's liveness, for health endpoints
	cleanups []func()
}

func Build(ctx context.Context, o Options) (*Stack, error) {
	spine, spineCleanup, err := spinech.FromEnv(ctx)
	if err != nil {
		return nil, fmt.Errorf("clickhouse spine: %w", err)
	}
	key := os.Getenv(auth.EnvServiceSecret) // keys the aggregate events' dedupe hash - a secret neither database holds
	if key == "" {
		spineCleanup()
		return nil, fmt.Errorf("%s is not set - aggregate events need it", auth.EnvServiceSecret)
	}
	rec := analytics.NewRecorder(o.Queries, spine)
	rec.SetAggregateKey([]byte(key))
	st := &Stack{
		Recorder: rec, Roster: analytics.NewRoster(o.Queries), Traits: analytics.NewTraitCompute(o.Queries, spine),
		Spine: spine, CHPing: spine.Ping, cleanups: []func(){spineCleanup},
	}
	// retention_action=archive writes aged data out before deleting it - unset, the sweep fails closed and deletes nothing
	if o.ArchiveStore != nil {
		rec.SetArchiveSink(archivefile.NewStorageSink(o.ArchiveStore, o.ArchivePrefix))
	}
	if qURL := os.Getenv("SIGNALS_QUEUE_URL"); qURL != "" {
		q, err := spinequeue.New(ctx, qURL)
		if err != nil {
			st.Close()
			return nil, fmt.Errorf("signals ingest queue: %w", err)
		}
		st.Queue = q
		st.cleanups = append(st.cleanups, q.Close)
		if o.WrapQueue {
			rec.WrapSpine(q.WrapSpine) // last, so every append the Recorder makes goes through the queue
			slog.InfoContext(ctx, "signals ingest queue enabled", "url", qURL)
		}
	}
	return st, nil
}

// Close releases in reverse build order: the queue connection first, then the ClickHouse store (which drains its ingest buffer) - call before the DB pools close
func (s *Stack) Close() {
	for _, v := range slices.Backward(s.cleanups) {
		v()
	}
}

type TraitRoster interface {
	TraitComputeChannels(ctx context.Context) ([]uuid.UUID, error)
	MarkTraitsComputed(ctx context.Context, channelID uuid.UUID, at time.Time) error
	MarkTraitsAttempted(ctx context.Context, channelID uuid.UUID, at time.Time) error
}

type TraitComputer interface {
	ComputeTraits(ctx context.Context, channelID uuid.UUID, now time.Time, lc analytics.LifecycleWindows) (int, error)
}

// TraitComputeJob is the trait-compute body (RFM / lifecycle / engagement), run when core's scheduler asks for it
// Lifecycle windows are per-channel so staging matches the catalog's repurchase cadence, falling back to the registered defaults
func TraitComputeJob(roster TraitRoster, traits TraitComputer, cfgSvc Settings) func(context.Context) error {
	return func(ctx context.Context) error {
		chs, err := roster.TraitComputeChannels(ctx)
		if err != nil {
			return err
		}
		now := time.Now()
		var errs []error
		for _, chID := range chs {
			if ctx.Err() != nil {
				return errors.Join(append(errs, ctx.Err())...) // the rest are stalest next time, so they go first
			}
			cfg := func(key string, def int) int {
				if v, err := cfgSvc.Int(ctx, key, &chID); err == nil && v > 0 {
					return int(v)
				}
				return def
			}
			lc := analytics.LifecycleWindows{
				NewDays:    cfg("signals/synapse/lifecycle_new_days", analytics.DefaultLifecycleWindows.NewDays),
				ActiveDays: cfg("signals/synapse/lifecycle_active_days", analytics.DefaultLifecycleWindows.ActiveDays),
				AtRiskDays: cfg("signals/synapse/lifecycle_at_risk_days", analytics.DefaultLifecycleWindows.AtRiskDays),
			}
			if err := roster.MarkTraitsAttempted(ctx, chID, time.Now()); err != nil {
				errs = append(errs, fmt.Errorf("channel %s: mark attempted: %w", chID, err))
			}
			if _, err := traits.ComputeTraits(ctx, chID, now, lc); err != nil {
				errs = append(errs, fmt.Errorf("channel %s: %w", chID, err)) // one channel failing must not cost the others their traits
				continue
			}
			if err := roster.MarkTraitsComputed(ctx, chID, time.Now()); err != nil {
				errs = append(errs, fmt.Errorf("channel %s: mark computed: %w", chID, err))
			}
		}
		return errors.Join(errs...)
	}
}
