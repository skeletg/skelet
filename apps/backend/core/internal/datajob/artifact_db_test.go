package datajob

import (
	"context"
	"database/sql"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

func (r runnerRig) exists(t *testing.T, id uuid.UUID) bool {
	t.Helper()
	var n int
	if err := r.conn.QueryRow(`SELECT count(*) FROM data_jobs WHERE id = $1`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n == 1
}

// History is pruned long after a file's own retention, so by then a row has usually lost its file already. The rows that
// still have one are those something went wrong with - a run reaped after its runner died or a cancelled import, neither
// of which is ever given an expiry, and a file the store refused to delete. Pruning took their rows and left the files
// with nothing pointing at them, in the private store, for good
func TestPruningHistoryDeletesAFileBeforeItsRow(t *testing.T) {
	rig := newRunnerRig(t, nil)
	reaped, cancelled, recent := rig.queue(t), rig.queue(t), rig.queue(t)
	if _, err := rig.conn.Exec(`UPDATE data_jobs SET status = 'failed', finished_at = NOW() - interval '20 years', expires_at = NULL WHERE id = ANY($1::uuid[])`,
		"{"+reaped.ID.String()+","+cancelled.ID.String()+"}"); err != nil {
		t.Fatal(err)
	}
	if _, err := rig.conn.Exec(`UPDATE data_jobs SET status = 'failed', finished_at = NOW() - interval '1 hour', expires_at = NULL WHERE id = $1`, recent.ID); err != nil {
		t.Fatal(err)
	}

	broken := *rig.svc
	broken.blobs = failingDelete{rig.blobs}
	if err := broken.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, job := range map[string]Job{"reaped": reaped, "cancelled": cancelled} {
		if !rig.exists(t, job.ID) {
			t.Fatalf("the %s job's row was pruned while the store still held its file", name)
		}
		if !rig.status(t, job.ID).HasArtifact() {
			t.Fatalf("the %s job lost its key though its file was never deleted", name)
		}
	}

	if err := rig.svc.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, job := range map[string]Job{"reaped": reaped, "cancelled": cancelled} {
		if _, there := rig.blobs.stored(job.ObjectKey); there {
			t.Errorf("the %s job's file outlived its row", name)
		}
		if rig.exists(t, job.ID) {
			t.Errorf("the %s job's row was kept after its file was deleted", name)
		}
	}
	// Inside the history window nothing changes: the row and, with no expiry to say otherwise, its file
	if _, there := rig.blobs.stored(recent.ObjectKey); !there || !rig.exists(t, recent.ID) {
		t.Error("a run finished an hour ago lost its row or its file to the prune")
	}
}

// A database that loses one answer: the first write of a job's result either never runs, or runs and is never heard from
type lostFinish struct {
	*sql.DB
	landed bool
	asked  atomic.Int32
}

func (l *lostFinish) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	if !strings.Contains(q, "name: FinishDataJob") || l.asked.Add(1) != 1 {
		return l.DB.QueryRowContext(ctx, q, args...)
	}
	if l.landed {
		if _, err := l.ExecContext(ctx, q, args...); err != nil {
			panic(err)
		}
	}
	late, cancel := context.WithDeadline(ctx, time.Unix(0, 0))
	defer cancel()
	return l.DB.QueryRowContext(late, q, args...)
}

type twoRows struct{}

func (twoRows) Columns(context.Context) ([]dataio.Field, error) { return nil, nil }
func (twoRows) Stream(_ context.Context, emit func(*dataio.Row) error) error {
	for _, sku := range []string{"A", "B"} {
		r := dataio.NewRow()
		r.Set("sku", sku)
		if err := emit(r); err != nil {
			return err
		}
	}
	return nil
}

func exportRig(t *testing.T, conn db.DBTX) (*Service, *fakeBlobs) {
	t.Helper()
	reg := dataio.NewRegistry()
	reg.Register(dataio.Resource{
		Slug: "outs", Label: "Outs", Group: "Test", ViewPermission: "test.view",
		Fields:      []dataio.Field{{Name: "sku", Type: dataio.FieldText}},
		NewExporter: func(context.Context, dataio.Opts) (dataio.Exporter, error) { return twoRows{}, nil },
	})
	blobs := newFakeBlobs()
	svc := New(db.New(conn), reg, blobs)
	svc.renewEvery = 50 * time.Millisecond
	svc.leaseSeconds = 5
	return svc, blobs
}

// An export stores its file and then records it. When the record couldn't be written the file stayed - every row of the
// export, in the private store, under a key no row holds and no sweep will ever list
func TestAnExportWhoseResultIsNotRecordedLeavesNoFile(t *testing.T) {
	conn := testdb.Require(t)
	if _, err := conn.Exec(`DELETE FROM data_jobs`); err != nil {
		t.Fatal(err)
	}
	svc, blobs := exportRig(t, &lostFinish{DB: conn})
	job, err := svc.QueueExport(context.Background(), ExportRequest{Resource: "outs", Format: dataio.FormatCSV})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusFailed || got.HasArtifact() {
		t.Fatalf("status %s, key %q - want a failed job that names no file", got.Status, got.ObjectKey)
	}
	blobs.mu.Lock()
	defer blobs.mu.Unlock()
	if len(blobs.objects) != 0 {
		t.Errorf("%d files left in the store with no row naming them", len(blobs.objects))
	}
	if len(blobs.deleted) != 1 || !strings.Contains(blobs.deleted[0], job.ID.String()) {
		t.Errorf("deleted %v, want the export's own file", blobs.deleted)
	}
}

// The other way an answer is lost: the write landed and only its reply didn't. The row names the file, so the file stays
func TestAnExportWhoseResultWasRecordedAfterAllKeepsItsFile(t *testing.T) {
	conn := testdb.Require(t)
	if _, err := conn.Exec(`DELETE FROM data_jobs`); err != nil {
		t.Fatal(err)
	}
	svc, blobs := exportRig(t, &lostFinish{DB: conn, landed: true})
	job, err := svc.QueueExport(context.Background(), ExportRequest{Resource: "outs", Format: dataio.FormatCSV})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	got, err := svc.Get(context.Background(), job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusSucceeded || !got.HasArtifact() {
		t.Fatalf("status %s, key %q - want the succeeded row the write left", got.Status, got.ObjectKey)
	}
	if body, there := blobs.stored(got.ObjectKey); !there || !strings.Contains(string(body), "sku") {
		t.Error("the file a succeeded export's row names was deleted")
	}
}
