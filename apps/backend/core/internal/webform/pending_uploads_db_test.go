package webform

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// A store held in memory: what was sent to a signed URL is there, and what was deleted is not
type heldFiles struct {
	mu        sync.Mutex
	objects   map[string]bool
	failing   map[string]bool
	onDeleted func(key string)
}

func (h *heldFiles) PresignUpload(context.Context, string, string, int64, time.Duration) (string, error) {
	return "https://upload.test", nil
}
func (h *heldFiles) Head(_ context.Context, key string) (int64, string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.objects[key] {
		return 0, "", errors.New("uploaded file not received")
	}
	return 100, "application/pdf", nil
}
func (h *heldFiles) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, errors.New("unused")
}
func (h *heldFiles) MaxUploadBytes() int64 { return 1 << 20 }
func (h *heldFiles) Public() bool          { return false }
func (h *heldFiles) Delete(_ context.Context, key string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.failing[key] {
		return errors.New("storage down")
	}
	delete(h.objects, key)
	if h.onDeleted != nil {
		h.onDeleted(key)
	}
	return nil
}
func (h *heldFiles) has(key string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.objects[key]
}

// The service over the real tables: a live form with one file field and one required answer
type pendingRig struct {
	t     *testing.T
	ctx   context.Context
	conn  *sql.DB
	svc   *Service
	repo  *postgresRepository
	store *heldFiles
	form  Form
}

func newPendingRig(t *testing.T) *pendingRig {
	t.Helper()
	conn := testdb.Require(t)
	r := &pendingRig{t: t, ctx: context.Background(), conn: conn, store: &heldFiles{objects: map[string]bool{}, failing: map[string]bool{}}}
	r.repo = NewRepository(db.New(conn), txrunner.New(conn))
	r.svc = New(r.repo, formsOn{})
	r.svc.SetDeps(nil, r.store)
	var channelID uuid.UUID
	if err := conn.QueryRow(`SELECT id FROM channels ORDER BY created_at LIMIT 1`).Scan(&channelID); err != nil {
		t.Fatal(err)
	}
	form, err := r.repo.Create(r.ctx, channelID, SaveInput{Slug: "pu-" + uuid.NewString()[:8], Name: "Apply", Status: StatusActive,
		Fields: []Field{{Key: "name", Type: FieldText, Label: "Name", Required: true}, {Key: "cv", Type: FieldFile, Label: "CV"}}})
	if err != nil {
		t.Fatal(err)
	}
	r.form = form
	t.Cleanup(func() {
		_, _ = conn.Exec(`DELETE FROM web_form_pending_uploads WHERE object_key LIKE $1`, "webforms/"+form.ID.String()+"/%")
		_, _ = conn.Exec(`DELETE FROM web_forms WHERE id = $1`, form.ID)
	})
	return r
}

// A file picked in the form and sent to its signed URL, that long ago
func (r *pendingRig) upload(age time.Duration) string {
	r.t.Helper()
	_, key, err := r.svc.PresignUpload(r.ctx, r.form.ID, r.form.ChannelID, "cv", "cv.pdf", "application/pdf", 100)
	if err != nil {
		r.t.Fatal(err)
	}
	r.store.objects[key] = true
	if _, err := r.conn.Exec(`UPDATE web_form_pending_uploads SET created_at = now() - make_interval(secs => $2) WHERE object_key = $1`, key, age.Seconds()); err != nil {
		r.t.Fatal(err)
	}
	return key
}

func (r *pendingRig) pending(key string) bool {
	r.t.Helper()
	var n int
	if err := r.conn.QueryRow(`SELECT count(*) FROM web_form_pending_uploads WHERE object_key = $1`, key).Scan(&n); err != nil {
		r.t.Fatal(err)
	}
	return n == 1
}

func (r *pendingRig) submit(name, key string) error {
	_, err := r.svc.Submit(r.ctx, SubmitInput{FormID: r.form.ID, ChannelID: r.form.ChannelID,
		Values: map[string]any{"name": name}, Files: []SubmissionFile{{FieldKey: "cv", ObjectKey: key, Name: "cv.pdf"}}})
	return err
}

const twoDays = 48 * time.Hour

// A file a visitor picked and never sent the form for stayed in the store for good: nothing knew it was there
func TestAFormUploadNobodySubmittedIsSwept(t *testing.T) {
	r := newPendingRig(t)
	abandoned, fresh := r.upload(twoDays), r.upload(time.Hour)
	// Signed, and the file never sent
	neverSent := r.upload(twoDays)
	delete(r.store.objects, neverSent)

	n, err := r.svc.CleanupPendingUploads(r.ctx, 24*time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("swept %d (%v), want the two uploads a day past their signing", n, err)
	}
	if r.store.has(abandoned) || r.pending(abandoned) || r.pending(neverSent) {
		t.Error("an upload nobody submitted is still there, or still on record")
	}
	if !r.store.has(fresh) || !r.pending(fresh) {
		t.Error("the sweep took an upload signed an hour ago")
	}
}

// The file a submission kept is that submission's. It leaves the pending record in the write that records the submission
func TestASubmittedUploadIsNeverSwept(t *testing.T) {
	r := newPendingRig(t)
	key := r.upload(twoDays)

	if err := r.submit("Ana", key); err != nil {
		t.Fatal(err)
	}
	if r.pending(key) {
		t.Fatal("the upload is still pending after its form was submitted")
	}
	if n, err := r.svc.CleanupPendingUploads(r.ctx, 24*time.Hour); err != nil || n != 0 || !r.store.has(key) {
		t.Errorf("the sweep after the submission: %d (%v), file still there: %v - want it untouched", n, err, r.store.has(key))
	}
	var files string
	if err := r.conn.QueryRow(`SELECT files::text FROM web_form_submissions WHERE form_id = $1`, r.form.ID).Scan(&files); err != nil || !strings.Contains(files, key) {
		t.Errorf("the submission's files are %s (%v), want the upload", files, err)
	}
}

// A submission that is refused keeps nothing: the upload is still nobody's, and still on record to be swept
func TestARefusedSubmissionLeavesItsUploadPending(t *testing.T) {
	r := newPendingRig(t)
	key := r.upload(twoDays)

	var refused *SubmissionError
	if err := r.submit("", key); !errors.As(err, &refused) {
		t.Fatalf("a submission missing its required answer: %v, want it refused", err)
	}
	if !r.pending(key) || !r.store.has(key) {
		t.Fatal("the refused submission took the upload off the record")
	}
	// The visitor fixes the form and sends it again
	if err := r.submit("Ana", key); err != nil || r.pending(key) {
		t.Errorf("the second try: %v, still pending: %v", err, r.pending(key))
	}
}

// A file that could not be deleted stays on record, so the next run tries again - and the ones after it are not held up
func TestAFormUploadThatCannotBeDeletedStaysOnRecord(t *testing.T) {
	r := newPendingRig(t)
	stuck, other := r.upload(twoDays), r.upload(twoDays)
	r.store.failing[stuck] = true

	n, err := r.svc.CleanupPendingUploads(r.ctx, 24*time.Hour)
	if err == nil || n != 1 {
		t.Errorf("swept %d (%v), want the one that could go and an error for the one that could not", n, err)
	}
	if !r.pending(stuck) || !r.store.has(stuck) {
		t.Error("the upload that could not be deleted is off the record with its file still in the store")
	}
	if r.pending(other) || r.store.has(other) {
		t.Error("the upload after it was left behind")
	}
	r.store.failing[stuck] = false
	if n, err := r.svc.CleanupPendingUploads(r.ctx, 24*time.Hour); err != nil || n != 1 || r.store.has(stuck) {
		t.Errorf("the next run: %d (%v), want the one left behind taken", n, err)
	}
}

// The moment that matters: a form left open for a day is submitted just as the sweep reaches its upload. Whichever gets
// to the row first decides, and the other waits - so there is never a submission pointing at a file the sweep deleted
func TestTheSweepWaitsForASubmissionThatHoldsTheUpload(t *testing.T) {
	r := newPendingRig(t)
	key := r.upload(twoDays)

	holding, release := make(chan struct{}), make(chan struct{})
	submitted := make(chan error, 1)
	go func() {
		submitted <- r.repo.HoldingUploads(r.ctx, []string{key}, func(repo Repository) error {
			close(holding)
			<-release
			return repo.ClearPendingUploads(r.ctx, []string{key})
		})
	}()
	<-holding

	swept := make(chan error, 1)
	var took bool
	go func() {
		var err error
		took, err = r.repo.SweepPendingUpload(r.ctx, key, func(ctx context.Context) error { return r.store.Delete(ctx, key) })
		swept <- err
	}()
	select {
	case err := <-swept:
		t.Fatalf("the sweep did not wait for the submission holding the upload (took %v, %v)", took, err)
	case <-time.After(300 * time.Millisecond):
	}

	close(release)
	if err := <-submitted; err != nil {
		t.Fatal(err)
	}
	if err := <-swept; err != nil || took {
		t.Fatalf("after the submission kept the file the sweep reports took=%v (%v), want it to find nothing to take", took, err)
	}
	if !r.store.has(key) {
		t.Fatal("the sweep deleted a file a submission had just kept")
	}
}
