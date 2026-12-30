package datajob

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/dataio"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/dbconn"
	"github.com/skeletg/skelet/apps/backend/core/lib/safego"
)

const (
	tickInterval = time.Second
	// How often the heartbeat renews the lease, which is also how quickly a cancellation is noticed
	defaultRenewEvery = 2 * time.Second
	// The heartbeat renews on a timer whatever the rows are doing, so this only bounds how long a crashed runner holds a job
	defaultLeaseSeconds = 120
	// One at a time - a second claimed job would wait out the first with nothing renewing its lease, and be claimed again elsewhere
	claimBatch = 1
	// A job that kills the process on every attempt must stop being retried, or it takes the runner down forever
	maxAttempts = 3
	sweepBatch  = 500
)

// The lease went to another runner, or the job was cancelled, before this one finished - its result is dropped rather than written over theirs
var errLostLease = errors.New("data job is no longer held by this runner") //apperr:unclassified the runner's own signal that the job went to another runner or was cancelled - it drops its result, and nothing is answered with it

// Run is the claim loop - one process or twenty, SKIP LOCKED keeps them off each other's rows
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(tickInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := s.tick(ctx); err != nil && !errors.Is(err, context.Canceled) {
				slog.ErrorContext(ctx, "data job tick failed", "error", err)
			}
			safego.Beat(ctx)
		}
	}
}

// The claim runs on a bounded context: the loop's has no deadline, and a claim waiting on a lock would stop every import and export from starting until the lock is let go
func (s *Service) claim(ctx context.Context) ([]db.DataJob, error) {
	ctx, cancel := dbconn.Bound(ctx)
	defer cancel()
	return s.q.ClaimDueDataJobs(ctx, db.ClaimDueDataJobsParams{
		LeaseSeconds: s.leaseSeconds,
		MaxAttempts:  maxAttempts,
		BatchSize:    claimBatch,
	})
}

func (s *Service) tick(ctx context.Context) error {
	rows, err := s.claim(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		job := toJob(row)
		ctx := applog.With(applog.NewRun(ctx, "datajob"), "job", job.ID, "resource", job.Resource, "direction", job.Direction)
		if err := s.execute(ctx, job); err != nil {
			if errors.Is(err, context.Canceled) {
				return err // shutting down - the lease lapses and another process picks it up
			}
			if errors.Is(err, errLostLease) {
				slog.WarnContext(ctx, "data job finished after losing its lease, result dropped", "job", job.ID, "resource", job.Resource)
				continue
			}
			slog.ErrorContext(ctx, "data job failed", "job", job.ID, "resource", job.Resource, "direction", job.Direction, "error", err)
			s.fail(ctx, job, err)
		}
	}
	return nil
}

func (s *Service) execute(ctx context.Context, job Job) error {
	if s.blobs == nil {
		return ErrNoStorage
	}
	if job.badOptions {
		return apperr.Internal("the job's stored options could not be read")
	}
	// Its own cancel so a cancellation noticed mid-run unwinds the driver without touching the tick's ctx
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	var cancelled atomic.Bool
	var processed, total atomic.Int64
	beatDone := make(chan struct{})
	safego.Go(runCtx, "data job heartbeat", func(ctx context.Context) {
		defer close(beatDone)
		s.heartbeat(ctx, job.ID, &processed, &total, stop, &cancelled)
	})

	run := dataio.Run{
		Resource: job.Resource,
		Format:   job.Format,
		Opts:     s.opts(job),
		Progress: func(p, t int) { processed.Store(int64(p)); total.Store(int64(t)) },
	}
	err := func() (err error) {
		// a panic in a resource's setup or finish would otherwise take the whole process down, once per attempt
		defer func() {
			if rec := recover(); rec != nil {
				err = apperr.Internalf("data job panicked: %v", rec)
				slog.ErrorContext(ctx, "datajob panicked", "job", job.ID, "resource", job.Resource, "panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
			}
		}()
		if job.Direction == dataio.DirectionExport {
			return s.runExport(runCtx, job, run)
		}
		return s.runImport(runCtx, job, run)
	}()
	stop()
	<-beatDone
	// CancelDataJob already wrote the terminal row, so a run that stopped because of it is not a failure
	if cancelled.Load() {
		slog.InfoContext(ctx, "data job cancelled mid-run", "job", job.ID, "resource", job.Resource)
		return nil
	}
	return err
}

func (s *Service) opts(job Job) dataio.Opts {
	values := map[string]string{}
	for k, v := range job.Options {
		if k != localeOption {
			values[k] = v
		}
	}
	o := dataio.NewOpts(values)
	o.ChannelID = job.ChannelID
	o.Locale = job.Options[localeOption]
	o.DryRun = job.DryRun
	o.ActorID = job.AdminID
	return o
}

// Renews the lease on a timer for as long as the run lasts, whatever the rows are doing, and doubles as the cancellation check - the renewal is scoped to status='running', so a cancelled job renews 0 rows and that stops the run within one interval
func (s *Service) heartbeat(ctx context.Context, id uuid.UUID, processed, total *atomic.Int64, stop context.CancelFunc, cancelled *atomic.Bool) {
	t := time.NewTicker(s.renewEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		safego.Beat(ctx) // the tick that runs this job is inside it for as long as the job takes: this is the loop's sign of life meanwhile
		n, err := s.q.RenewDataJobLease(ctx, db.RenewDataJobLeaseParams{
			ID:            id,
			LeaseSeconds:  s.leaseSeconds,
			ProcessedRows: int32(processed.Load()),
			TotalRows:     int32(total.Load()),
		})
		if err != nil {
			if ctx.Err() == nil {
				slog.WarnContext(ctx, "data job lease renewal failed", "job", id, "error", err)
			}
			continue
		}
		if n == 0 {
			cancelled.Store(true)
			stop()
			return
		}
	}
}

// The export streams straight into the object store through a pipe, so the file never exists in memory
func (s *Service) runExport(ctx context.Context, job Job, run dataio.Run) error {
	codec, err := dataio.CodecFor(job.Format)
	if err != nil {
		return err
	}
	key := exportKey(job.ID, job.Resource, codec.Extension())

	pr, pw := io.Pipe()
	type outcome struct {
		res dataio.ExportResult
		err error
	}
	done := make(chan outcome, 1)
	//safego:recovered the export runs under its own recover just below, which fails the run and poisons the pipe
	go func() {
		var res dataio.ExportResult
		var err error
		func() {
			// a panicking export resource would kill the whole process from here - convert it to a
			// failed run and a poisoned pipe instead
			defer func() {
				if rec := recover(); rec != nil {
					err = apperr.Internalf("export panicked: %v", rec)
					slog.ErrorContext(ctx, "datajob export panicked", "resource", run.Resource, "panic", fmt.Sprint(rec), "stack", string(debug.Stack()))
				}
			}()
			res, err = s.reg.Export(ctx, run, pw)
		}()
		// CloseWithError is load-bearing: a plain Close finalises a TRUNCATED object that looks complete
		if err != nil {
			pw.CloseWithError(err)
		} else {
			pw.Close()
		}
		done <- outcome{res, err}
	}()

	counted := &countingReader{r: pr}
	uploadErr := s.blobs.UploadStream(ctx, key, codec.ContentType(), counted)
	// Drain so the producer can never block in Write after the upload gave up
	_, _ = io.Copy(io.Discard, pr) //nolint:errcheck // only draining - the producer's own error arrives through done
	pr.CloseWithError(uploadErr)
	out := <-done

	if out.err != nil {
		applog.Survived(ctx, s.blobs.Delete(ctx, key), "failed export's file left in storage", "job_id", job.ID, "key", key)
		return out.err
	}
	if uploadErr != nil {
		applog.Survived(ctx, s.blobs.Delete(ctx, key), "failed export's file left in storage", "job_id", job.ID, "key", key)
		return fmt.Errorf("store export: %w", uploadErr)
	}

	err = s.finish(ctx, job, db.FinishDataJobParams{
		Status:        string(StatusSucceeded),
		TotalRows:     int32(out.res.Rows),
		ProcessedRows: int32(out.res.Rows),
		Warnings:      []string{},
		ObjectKey:     key,
		ByteSize:      counted.n, // counted on the way past, so the size costs nothing extra
	})
	if err != nil {
		s.dropUnrecorded(ctx, job.ID, key)
	}
	return err
}

// Removes an export's file when no row names it. The file is stored before its row is written, so a write that fails left
// every row of the export in the private store under a key nothing held and no sweep would ever list
// The row is read again first: a write whose reply was lost has landed all the same, and an attempt that took the job over
// and finished first stored its file under this same key. When the row can't be read either, the file goes - a finished
// export with nothing to download can be run again, and a file nobody knows about can't be found
func (s *Service) dropUnrecorded(ctx context.Context, id uuid.UUID, key string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unrecordedDropTimeout)
	defer cancel()
	if row, err := s.q.GetDataJob(ctx, id); err == nil && row.ObjectKey == key {
		return
	}
	if err := s.blobs.Delete(ctx, key); err != nil {
		slog.WarnContext(ctx, "an export's file could not be removed after its result was not recorded", "job", id, "key", key, "error", err)
	}
}

// On a context of its own: the run's has usually ended by the time this is needed
const unrecordedDropTimeout = 30 * time.Second

// Writes the terminal row only while this runner still holds the job - a run whose lease was taken over, or that was cancelled, must not overwrite the current owner's result
func (s *Service) finish(ctx context.Context, job Job, p db.FinishDataJobParams) error {
	p.ID = job.ID
	p.Attempt = int32(job.Attempts)
	p.RetentionSeconds = int32(s.retention() / time.Second)
	ctx, cancel := dbconn.Bound(ctx) // the record of an outcome: bounded, so a write waiting on a lock cannot hold the loop on a job that has finished
	defer cancel()
	if _, err := s.q.FinishDataJob(ctx, p); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errLostLease
		}
		return err
	}
	return nil
}

func (s *Service) runImport(ctx context.Context, job Job, run dataio.Run) error {
	// Before the file is opened, so a refused import reads no row and applies none - and every row after this runs as
	// whoever queued it, on what they may do now
	ctx, err := s.asActor(ctx, job)
	if err != nil {
		return err
	}
	src, err := s.blobs.GetStream(ctx, job.ObjectKey)
	if err != nil {
		return fmt.Errorf("read upload: %w", err)
	}
	defer src.Close()

	res, err := s.reg.Import(ctx, run, src)
	if err != nil {
		return err
	}
	if err := s.saveErrors(ctx, job.ID, res.Errors); err != nil {
		slog.WarnContext(ctx, "data job error rows could not be stored", "job", job.ID, "error", err)
	}

	// A file where every row failed is a failed job, not a successful one that happens to have done nothing
	status := StatusSucceeded
	if res.Failed > 0 && res.Created == 0 && res.Updated == 0 {
		status = StatusFailed
	}
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return s.finish(ctx, job, db.FinishDataJobParams{
		Status:          string(status),
		TotalRows:       int32(res.Total),
		ProcessedRows:   int32(res.Total),
		CreatedRows:     int32(res.Created),
		UpdatedRows:     int32(res.Updated),
		SkippedRows:     int32(res.Skipped),
		FailedRows:      int32(res.Failed),
		ErrorSummary:    summarise(res.Errors),
		Warnings:        warnings,
		ErrorsTruncated: res.Truncated,
		ObjectKey:       job.ObjectKey,
		ByteSize:        job.ByteSize,
	})
}

func (s *Service) saveErrors(ctx context.Context, jobID uuid.UUID, errs []dataio.RowError) error {
	if len(errs) == 0 {
		return nil
	}
	lines := make([]int32, len(errs))
	refs := make([]string, len(errs))
	messages := make([]string, len(errs))
	for i, e := range errs {
		lines[i], refs[i], messages[i] = int32(e.Line), e.Ref, e.Message
	}
	return s.q.InsertDataJobErrors(ctx, db.InsertDataJobErrorsParams{
		JobID:    jobID,
		Lines:    lines,
		Refs:     refs,
		Messages: messages,
	})
}

// A failure still writes whatever counts the run reached - "it died at row 40,000" is the useful part
func (s *Service) fail(ctx context.Context, job Job, cause error) {
	err := s.finish(ctx, job, db.FinishDataJobParams{
		Status:       string(StatusFailed),
		ErrorSummary: dataio.TrimMessage(cause.Error()),
		Warnings:     []string{},
		ObjectKey:    job.ObjectKey,
		ByteSize:     job.ByteSize,
	})
	if err != nil && !errors.Is(err, errLostLease) {
		slog.ErrorContext(ctx, "could not mark data job failed", "job", job.ID, "error", err)
	}
}

// Sweep deletes artifacts past their retention and prunes long-finished rows - registered as a scheduled job
func (s *Service) Sweep(ctx context.Context) error {
	if s.blobs == nil {
		return nil
	}
	expired, err := s.q.ListExpiredDataJobArtifacts(ctx, sweepBatch)
	if err != nil {
		return err
	}
	for _, row := range expired {
		if err := s.dropArtifact(ctx, row.ID, row.ObjectKey); err != nil {
			return err
		}
	}
	// A job whose runner died past its retry budget would otherwise read as running forever
	if n, err := s.q.ReapStuckDataJobs(ctx, maxAttempts); err != nil {
		slog.WarnContext(ctx, "could not reap stuck data jobs", "error", err)
	} else if n > 0 {
		slog.WarnContext(ctx, "marked stuck data jobs failed", "count", n)
	}

	// The rows outlive their files by design, but not forever - and never the other way round. A row leaving the history
	// that still names a file loses the file first, and stays if the store wouldn't let it go: the row is the only record
	// of where the file is
	cutoff := s.now().Add(-s.historyRetention(ctx))
	prunable, err := s.q.ListPrunableDataJobArtifacts(ctx, db.ListPrunableDataJobArtifactsParams{Before: cutoff, BatchSize: sweepBatch})
	if err != nil {
		return err
	}
	for _, row := range prunable {
		if err := s.dropArtifact(ctx, row.ID, row.ObjectKey); err != nil {
			return err
		}
	}
	if _, err := s.q.DeleteDataJobsBefore(ctx, cutoff); err != nil {
		return err
	}
	return nil
}

// The object goes first and the key is cleared only once it's gone, so a failed delete is retried on the next sweep instead
// of orphaning the file
func (s *Service) dropArtifact(ctx context.Context, id uuid.UUID, key string) error {
	if err := s.blobs.Delete(ctx, key); err != nil {
		slog.WarnContext(ctx, "could not delete a data job artifact", "job", id, "key", key, "error", err)
		return nil
	}
	return s.q.ClearDataJobArtifact(ctx, db.ClearDataJobArtifactParams{ID: id, ObjectKey: key})
}

// Tallies what passes through on the way to the store, so byte_size costs no extra round trip
type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}
