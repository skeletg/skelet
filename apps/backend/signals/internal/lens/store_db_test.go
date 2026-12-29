package lens

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
	signalsdb "github.com/skeletg/skelet/apps/backend/signals/internal/db/sqlc"
)

func lensDB(t *testing.T) *sql.DB {
	t.Helper()
	return testdb.RequireSignals(t)
}

func signalsdbNew(conn *sql.DB) *signalsdb.Queries { return signalsdb.New(conn) }

type memBlobs struct {
	mu      sync.Mutex
	objects map[string][]byte
	puts    int
	gets    int
	failPut bool
}

func (m *memBlobs) PutBytes(_ context.Context, key string, data []byte, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failPut {
		return errors.New("storage down")
	}
	if m.objects == nil {
		m.objects = map[string][]byte{}
	}
	m.puts++
	m.objects[key] = data
	return nil
}

func (m *memBlobs) GetBytes(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.gets++
	b, ok := m.objects[key]
	if !ok {
		return nil, errors.New("no such key")
	}
	return b, nil
}

func (m *memBlobs) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func lensService(t *testing.T, conn *sql.DB, cfg Settings) (*Service, *memBlobs) {
	t.Helper()
	if cfg == nil {
		cfg = stubSettings{values: map[string]string{}}
	}
	// Every visitor is recorded unless the test sets its own sample, so a test's visitor ids don't have to fall inside the default one
	if stub, ok := cfg.(stubSettings); ok {
		if _, set := stub.values[cfgReplaySamplingRate]; !set {
			stub.values[cfgReplaySamplingRate] = "100"
		}
	}
	svc := NewService(signalsdb.New(conn), analytics.NewRecorder(nil, &fakeSpine{}), cfg, nil)
	blobs := &memBlobs{}
	svc.SetBlobStore(blobs)
	return svc, blobs
}

func rrweb(t *testing.T, at time.Time, n int) json.RawMessage {
	t.Helper()
	evs := make([]map[string]any, n)
	for i := range evs {
		evs[i] = map[string]any{"type": 3, "timestamp": at.Add(time.Duration(i) * time.Second).UnixMilli()}
	}
	raw, _ := json.Marshal(evs)
	return raw
}

func sessionRow(t *testing.T, conn *sql.DB, sid uuid.UUID) (events int64, chunks int) {
	t.Helper()
	if err := conn.QueryRow(`SELECT event_count, (SELECT count(*) FROM lens_session_chunks WHERE session_id = $1) FROM lens_sessions WHERE id = $1`, sid).Scan(&events, &chunks); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return events, chunks
}

func cleanupSession(t *testing.T, conn *sql.DB, sid uuid.UUID) {
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM lens_sessions WHERE id = $1`, sid) })
}

func TestARetransmittedChunkWritesNothingTwice(t *testing.T) {
	conn := lensDB(t)
	svc, blobs := lensService(t, conn, nil)
	ch, sid := uuid.New(), uuid.New()
	cleanupSession(t, conn, sid)
	b := ReplayBatch{SessionID: sid.String(), AnonID: "anon-1", Seq: 0, Page: "/", Viewport: "desktop", Events: rrweb(t, time.Now(), 3)}
	svc.IngestReplay(context.Background(), ch, "ua", b, uuid.Nil)
	b.Events = rrweb(t, time.Now(), 7)
	svc.IngestReplay(context.Background(), ch, "ua", b, uuid.Nil)
	if events, chunks := sessionRow(t, conn, sid); events != 3 || chunks != 1 {
		t.Fatalf("after a retransmit: %d events in %d chunks, want 3 in 1", events, chunks)
	}
	if blobs.puts != 1 {
		t.Errorf("the retransmit uploaded again (%d puts), replacing the stored chunk", blobs.puts)
	}
}

// The recorder asks whether to record; the server holds to the answer it gave, because not everything that posts here asked
func TestReplaySettingsHoldOnTheServer(t *testing.T) {
	conn := lensDB(t)
	ctx := context.Background()
	in, out := "", ""
	for i := 0; in == "" || out == ""; i++ {
		id := "anon-" + strconv.Itoa(i)
		if sampleBucket(id) < 10 {
			in = id
		} else {
			out = id
		}
	}
	for name, tc := range map[string]struct {
		settings map[string]string
		anon     string
		customer uuid.UUID
		want     int
	}{
		"replay off stores nothing":                       {map[string]string{cfgReplayEnabled: "false", cfgReplaySamplingRate: "100"}, in, uuid.Nil, 0},
		"replay off, signed in, still nothing":            {map[string]string{cfgReplayEnabled: "false", cfgReplaySamplingRate: "100"}, in, uuid.New(), 0},
		"a visitor outside the sample isn't recorded":     {map[string]string{cfgReplaySamplingRate: "10"}, out, uuid.Nil, 0},
		"a visitor inside it is":                          {map[string]string{cfgReplaySamplingRate: "10"}, in, uuid.Nil, 1},
		"a signed-in customer is recorded outside it":     {map[string]string{cfgReplaySamplingRate: "10"}, out, uuid.New(), 1},
		"a sample of nobody still records the signed-in":  {map[string]string{cfgReplaySamplingRate: "0"}, in, uuid.New(), 1},
		"a sample of nobody records no anonymous visitor": {map[string]string{cfgReplaySamplingRate: "0"}, in, uuid.Nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			svc, _ := lensService(t, conn, stubSettings{values: tc.settings})
			sid := uuid.New()
			cleanupSession(t, conn, sid)
			svc.IngestReplay(ctx, uuid.New(), "ua", ReplayBatch{SessionID: sid.String(), AnonID: tc.anon, Seq: 0, Events: rrweb(t, time.Now(), 2)}, tc.customer)
			if _, chunks := sessionRow(t, conn, sid); chunks != tc.want {
				t.Fatalf("%d chunks stored, want %d", chunks, tc.want)
			}
		})
	}
}

func TestAFlushNamingAnotherVisitorsSessionIsDropped(t *testing.T) {
	conn := lensDB(t)
	svc, _ := lensService(t, conn, nil)
	ch, sid := uuid.New(), uuid.New()
	cleanupSession(t, conn, sid)
	svc.IngestReplay(context.Background(), ch, "ua", ReplayBatch{SessionID: sid.String(), AnonID: "owner", Seq: 0, Events: rrweb(t, time.Now(), 2)}, uuid.Nil)
	svc.IngestReplay(context.Background(), ch, "ua", ReplayBatch{SessionID: sid.String(), AnonID: "intruder", Seq: 1, Events: rrweb(t, time.Now(), 2)}, uuid.Nil)
	if _, chunks := sessionRow(t, conn, sid); chunks != 1 {
		t.Fatalf("another visitor appended to the recording: %d chunks", chunks)
	}
}

func TestReplayLimitsHoldOnTheServer(t *testing.T) {
	conn := lensDB(t)
	svc, _ := lensService(t, conn, stubSettings{values: map[string]string{cfgReplayMaxMinutes: "1"}})
	ch, sid := uuid.New(), uuid.New()
	cleanupSession(t, conn, sid)
	start := time.Now().Add(-time.Hour)
	ingest := func(seq int32, at time.Time) {
		svc.IngestReplay(context.Background(), ch, strings.Repeat("ü", 300), ReplayBatch{SessionID: sid.String(), AnonID: "anon-1", Seq: seq, Events: rrweb(t, at, 1)}, uuid.Nil)
	}
	ingest(0, start)
	ingest(1, start.Add(30*time.Second))
	ingest(2, start.Add(1*time.Minute+replayGrace+time.Second))
	ingest(maxReplayChunks, start.Add(40*time.Second))
	if _, chunks := sessionRow(t, conn, sid); chunks != 2 {
		t.Fatalf("%d chunks kept, want the two inside the length cap and none past the seq bound", chunks)
	}
	var ua string
	if err := conn.QueryRow(`SELECT user_agent FROM lens_sessions WHERE id = $1`, sid).Scan(&ua); err != nil {
		t.Fatalf("a multibyte user agent cost the session its row: %v", err)
	}
	if len(ua) > maxUserAgent {
		t.Errorf("user agent kept %d bytes", len(ua))
	}
}

func TestThePlayerGetsABoundedRecording(t *testing.T) {
	conn := lensDB(t)
	svc, blobs := lensService(t, conn, nil)
	ch, sid := uuid.New(), uuid.New()
	cleanupSession(t, conn, sid)
	for seq := range int32(4) {
		svc.IngestReplay(context.Background(), ch, "ua", ReplayBatch{SessionID: sid.String(), AnonID: "anon-1", Seq: seq, Events: rrweb(t, time.Now().Add(time.Duration(seq)*time.Second), 50)}, uuid.Nil)
	}
	full, err := svc.SessionEvents(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	defer func(prev int) { maxReplayReadBytes = prev }(maxReplayReadBytes)
	maxReplayReadBytes = len(full) / 3
	blobs.gets = 0
	capped, err := svc.SessionEvents(context.Background(), sid)
	if err != nil {
		t.Fatal(err)
	}
	var evs []json.RawMessage
	if err := json.Unmarshal(capped, &evs); err != nil || len(evs) == 0 || len(capped) >= len(full) {
		t.Fatalf("capped read = %d bytes (%d events), full = %d - want a valid, shorter recording", len(capped), len(evs), len(full))
	}
	if blobs.gets == 4 {
		t.Error("every chunk was still downloaded after the budget ran out")
	}
}

func snapshotEvent(layout, html string) Event {
	return Event{Type: "snapshot", PageKey: "/p", Viewport: "desktop", LayoutHash: layout, HTML: html, Width: 1200, Height: 900}
}

func TestAKnownLayoutsBackdropIsNeverReplaced(t *testing.T) {
	conn := lensDB(t)
	svc, blobs := lensService(t, conn, nil)
	ch := uuid.New()
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM lens_page_snapshots WHERE channel_id = $1`, ch) })
	svc.Ingest(context.Background(), ch, "anon-1", analytics.Hit{}, Batch{Events: []Event{snapshotEvent("abc", `{"real":true}`)}}, uuid.Nil)
	svc.Ingest(context.Background(), ch, "intruder", analytics.Hit{}, Batch{Events: []Event{snapshotEvent("abc", `{"forged":true}`)}}, uuid.Nil)
	hm, ok, err := svc.Heatmap(context.Background(), ch, "/p", "desktop", "")
	if err != nil || !ok {
		t.Fatalf("heatmap ok=%v err=%v", ok, err)
	}
	if !strings.Contains(hm.SnapshotJSON, "real") || blobs.puts != 1 {
		t.Fatalf("backdrop = %s after %d uploads, want the first capture kept", hm.SnapshotJSON, blobs.puts)
	}

	for i := range maxSnapshotLayouts + 5 {
		svc.Ingest(context.Background(), ch, "anon-1", analytics.Hit{}, Batch{Events: []Event{snapshotEvent(fmt.Sprintf("l%d", i), `{}`)}}, uuid.Nil)
	}
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM lens_page_snapshots WHERE channel_id = $1`, ch).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != maxSnapshotLayouts {
		t.Errorf("%d layouts stored for one page state, want the %d cap", n, maxSnapshotLayouts)
	}
}

func TestAFailedUploadLeavesNoRowBehind(t *testing.T) {
	conn := lensDB(t)
	svc, blobs := lensService(t, conn, nil)
	blobs.failPut = true
	ch := uuid.New()
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM lens_page_snapshots WHERE channel_id = $1`, ch) })
	svc.Ingest(context.Background(), ch, "anon-1", analytics.Hit{}, Batch{Events: []Event{snapshotEvent("abc", `{}`)}}, uuid.Nil)
	var n int
	if err := conn.QueryRow(`SELECT count(*) FROM lens_page_snapshots WHERE channel_id = $1`, ch).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("a snapshot row survived its failed upload")
	}
}

func signalsdbRecordAI(ch uuid.UUID, source, agent, key, term string, results int32) signalsdb.RecordAIActivityParams {
	return signalsdb.RecordAIActivityParams{DedupeKey: key + ch.String(), ChannelID: ch, Day: time.Now().UTC(), Source: source, Agent: agent,
		Tools: []string{"search_products"}, Terms: []string{term}, Results: []int32{results}}
}

// A store that lets a test stand between a chunk being stored and its row being written
type heldBlobs struct {
	memBlobs
	stored chan struct{}    // one send per object stored
	hold   chan struct{}    // when set, a put returns only once this closes
	after  func(key string) // when set, runs after an object is stored
}

func (h *heldBlobs) PutBytes(ctx context.Context, key string, data []byte, ctype string) error {
	if err := h.memBlobs.PutBytes(ctx, key, data, ctype); err != nil {
		return err
	}
	if h.stored != nil {
		h.stored <- struct{}{}
	}
	if h.hold != nil {
		<-h.hold
	}
	if h.after != nil {
		h.after(key)
	}
	return nil
}

func (h *heldBlobs) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err // a real store refuses a request whose context has ended
	}
	return h.memBlobs.Delete(ctx, key)
}

func (h *heldBlobs) keys() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, 0, len(h.objects))
	for k := range h.objects {
		out = append(out, k)
	}
	return out
}

// Two flushes of one sequence both pass the "is it taken" check before either has written its row, and each stores its
// chunk under a random key of its own. One row wins. The other's object had nothing pointing at it, so nothing ever
// deleted it - not the retention prune, which works from the rows
func TestTwoFlushesOfOneSequenceLeaveOneObject(t *testing.T) {
	conn := lensDB(t)
	svc, _ := lensService(t, conn, nil)
	blobs := &heldBlobs{stored: make(chan struct{}, 2), hold: make(chan struct{})}
	svc.SetBlobStore(blobs)
	ch, sid := uuid.New(), uuid.New()
	cleanupSession(t, conn, sid)
	b := ReplayBatch{SessionID: sid.String(), AnonID: "anon-1", Seq: 0, Page: "/", Viewport: "desktop", Events: rrweb(t, time.Now(), 3)}

	var done sync.WaitGroup
	for range 2 {
		done.Go(func() { svc.IngestReplay(context.Background(), ch, "ua", b, uuid.Nil) })
	}
	for range 2 {
		select {
		case <-blobs.stored:
		case <-time.After(10 * time.Second):
			t.Fatal("the two flushes never both reached the store - one saw the other's row, so this isn't the race")
		}
	}
	close(blobs.hold)
	done.Wait()

	var rowKey string
	if err := conn.QueryRow(`SELECT blob_key FROM lens_session_chunks WHERE session_id = $1 AND seq = 0`, sid).Scan(&rowKey); err != nil {
		t.Fatalf("the chunk's row: %v", err)
	}
	keys := blobs.keys()
	if len(keys) != 1 {
		t.Fatalf("%d objects stored for one chunk: %v", len(keys), keys)
	}
	if keys[0] != rowKey {
		t.Errorf("the object kept is %q and the row names %q - the wrong one was deleted", keys[0], rowKey)
	}
}

// The request that brought the chunk can end between the object being stored and the row being written, which is also the
// commonest way the insert fails - and the object must still go, on a context of its own
func TestAChunkWhoseRowIsNotWrittenLeavesNoObject(t *testing.T) {
	conn := lensDB(t)
	svc, _ := lensService(t, conn, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	blobs := &heldBlobs{after: func(string) { cancel() }}
	svc.SetBlobStore(blobs)
	ch, sid := uuid.New(), uuid.New()
	cleanupSession(t, conn, sid)

	svc.IngestReplay(ctx, ch, "ua", ReplayBatch{SessionID: sid.String(), AnonID: "anon-1", Seq: 0, Page: "/", Viewport: "desktop", Events: rrweb(t, time.Now(), 3)}, uuid.Nil)

	if blobs.puts != 1 {
		t.Fatalf("%d objects were stored, want the one the test cancels after", blobs.puts)
	}
	if _, chunks := sessionRow(t, conn, sid); chunks != 0 {
		t.Fatalf("the row was written after all (%d chunks), so this run proves nothing", chunks)
	}
	if keys := blobs.keys(); len(keys) != 0 {
		t.Errorf("an object with no row was left in the store: %v", keys)
	}
}
