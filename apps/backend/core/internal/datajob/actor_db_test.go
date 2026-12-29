package datajob

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// Stands in for the lookups wiring does: who the job's actor is now, and whether they may still run it
type fakeActors struct {
	asErr  error
	mayErr error
	admin  uuid.UUID // the admin the job's context carries

	asked    []uuid.UUID // admin then integration, as As was given them
	resource string
	channel  uuid.UUID
}

func (f *fakeActors) As(ctx context.Context, adminID, integrationID uuid.UUID) (context.Context, error) {
	f.asked = []uuid.UUID{adminID, integrationID}
	if f.asErr != nil {
		return nil, f.asErr
	}
	return auth.WithAdmin(ctx, &auth.Claims{AdminID: f.admin, Email: "queued@example.invalid"}), nil
}

func (f *fakeActors) MayImport(ctx context.Context, res dataio.Resource, channelID uuid.UUID) error {
	if c, ok := auth.AdminFromContext(ctx); !ok || c.AdminID != f.admin {
		return errors.New("the permission was checked outside the actor's context")
	}
	f.resource, f.channel = res.Slug, channelID
	return f.mayErr
}

// The rig's default: whoever queued it may run it, and the row sees no particular actor
type anyone struct{}

func (anyone) As(ctx context.Context, _, _ uuid.UUID) (context.Context, error) { return ctx, nil }
func (anyone) MayImport(context.Context, dataio.Resource, uuid.UUID) error     { return nil }

// A job row points at a real admin, integration and channel
func seedActors(t *testing.T, rig runnerRig) (admin, integration, channel uuid.UUID) {
	t.Helper()
	tag := "dj-" + uuid.NewString()[:8]
	if err := rig.conn.QueryRow(`INSERT INTO admin_users (email, password_hash, first_name, last_name) VALUES ($1, 'x', 'D', 'J') RETURNING id`, tag+"@example.invalid").Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if err := rig.conn.QueryRow(`INSERT INTO integrations (name, token_hash) VALUES ($1, $1) RETURNING id`, tag).Scan(&integration); err != nil {
		t.Fatal(err)
	}
	if err := rig.conn.QueryRow(`SELECT id FROM channels ORDER BY created_at LIMIT 1`).Scan(&channel); err != nil {
		t.Fatalf("no channel to queue on: %v", err)
	}
	t.Cleanup(func() {
		_, _ = rig.conn.Exec(`DELETE FROM data_jobs`)
		_, _ = rig.conn.Exec(`DELETE FROM admin_users WHERE id = $1`, admin)
		_, _ = rig.conn.Exec(`DELETE FROM integrations WHERE id = $1`, integration)
	})
	return admin, integration, channel
}

func queueAs(t *testing.T, rig runnerRig, admin, integration, channel uuid.UUID) Job {
	t.Helper()
	job, err := rig.svc.QueueImport(context.Background(), ImportRequest{Resource: "slow", Format: dataio.FormatCSV, AdminID: admin, IntegrationID: integration, ChannelID: channel},
		strings.NewReader("sku\nA\nB\n"))
	if err != nil {
		t.Fatal(err)
	}
	return job
}

// The upload route checked the uploader when the file arrived. The job ran later as nobody, which every guard reads as
// core acting on its own - so it ran whatever had happened to the uploader's access since
func TestAnImportIsRefusedWhenItsActorMayNoLongerRunIt(t *testing.T) {
	for name, tc := range map[string]struct {
		actors Actors
		want   string
	}{
		"the grant was revoked":          {&fakeActors{mayErr: ErrNotPermitted}, "no longer holds test.manage"},
		"the account is gone":            {&fakeActors{asErr: ErrActorInactive}, "no longer active"},
		"the lookup failed":              {&fakeActors{asErr: errors.New("connection refused")}, "connection refused"},
		"the permission check failed":    {&fakeActors{mayErr: errors.New("connection refused")}, "connection refused"},
		"nothing is there to ask at all": {nil, "check who queued"},
	} {
		t.Run(name, func(t *testing.T) {
			var built, applied atomic.Int32
			rig := newRunnerRig(t, func() (dataio.Importer, error) {
				built.Add(1)
				return rowFunc(func(context.Context, *dataio.Row) (dataio.Outcome, error) {
					applied.Add(1)
					return dataio.OutcomeCreated, nil
				}), nil
			})
			rig.svc.SetActors(tc.actors)
			admin, _, _ := seedActors(t, rig)
			job := queueAs(t, rig, admin, uuid.Nil, uuid.Nil)
			reads := rig.blobs.gets.Load()
			if err := rig.svc.tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			got := rig.status(t, job.ID)
			if got.Status != StatusFailed || !strings.Contains(got.ErrorSummary, tc.want) {
				t.Errorf("status %s, summary %q - want a failed job saying %q", got.Status, got.ErrorSummary, tc.want)
			}
			if built.Load() != 0 || applied.Load() != 0 || got.CreatedRows != 0 {
				t.Errorf("the importer was built %d times and applied %d rows", built.Load(), applied.Load())
			}
			if rig.blobs.gets.Load() != reads {
				t.Error("the file was opened before the actor was checked")
			}
			// Terminal: a refusal isn't retried into a different answer
			if err := rig.svc.tick(context.Background()); err != nil {
				t.Fatal(err)
			}
			if again := rig.status(t, job.ID); again.Status != StatusFailed || again.Attempts != got.Attempts {
				t.Errorf("the refused job ran again: status %s after %d attempts", again.Status, again.Attempts)
			}
		})
	}
}

func TestAnImportRunsAsTheActorThatQueuedIt(t *testing.T) {
	actors := &fakeActors{admin: uuid.New()}
	var rowsAs []uuid.UUID
	rig := newRunnerRig(t, func() (dataio.Importer, error) {
		return rowFunc(func(ctx context.Context, _ *dataio.Row) (dataio.Outcome, error) {
			if c, ok := auth.AdminFromContext(ctx); ok {
				rowsAs = append(rowsAs, c.AdminID)
			}
			return dataio.OutcomeCreated, nil
		}), nil
	})
	rig.svc.SetActors(actors)
	admin, integration, channel := seedActors(t, rig)
	job := queueAs(t, rig, admin, integration, channel)
	if err := rig.svc.tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := rig.status(t, job.ID)
	if got.Status != StatusSucceeded || got.CreatedRows != 2 {
		t.Fatalf("status %s, %d rows, summary %q", got.Status, got.CreatedRows, got.ErrorSummary)
	}
	if len(rowsAs) != 2 || rowsAs[0] != actors.admin || rowsAs[1] != actors.admin {
		t.Errorf("rows ran as %v, want both as the actor the lookup returned", rowsAs)
	}
	if len(actors.asked) != 2 || actors.asked[0] != admin || actors.asked[1] != integration {
		t.Errorf("looked up %v, want the job's admin and integration", actors.asked)
	}
	if actors.resource != "slow" || actors.channel != channel {
		t.Errorf("checked %q on %s, want the job's resource on its channel", actors.resource, actors.channel)
	}
}
