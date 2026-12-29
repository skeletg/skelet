package lens

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/signals/internal/analytics"
)

const mib = int64(1) << 20

// What the channel has stored on a day, given as days before today (UTC)
func seedReplayUsage(t *testing.T, conn *sql.DB, ch uuid.UUID, daysAgo int, bytes int64) {
	t.Helper()
	if _, err := conn.Exec(`INSERT INTO lens_replay_usage (channel_id, day, bytes) VALUES ($1, (now() AT TIME ZONE 'UTC')::date - $2::int, $3)
		ON CONFLICT (channel_id, day) DO UPDATE SET bytes = EXCLUDED.bytes`, ch, daysAgo, bytes); err != nil {
		t.Fatal(err)
	}
}

func replayUsage(t *testing.T, conn *sql.DB, ch uuid.UUID) int64 {
	t.Helper()
	var n int64
	if err := conn.QueryRow(`SELECT COALESCE(sum(bytes), 0) FROM lens_replay_usage WHERE channel_id = $1 AND day = (now() AT TIME ZONE 'UTC')::date`, ch).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// One chunk of a session of its own: session ids are the sender's to invent, which is why they bound nothing
func (r replayRig) chunk(ch uuid.UUID) (stored bool) {
	r.t.Helper()
	sid := uuid.New()
	r.t.Cleanup(func() { _, _ = r.conn.Exec(`DELETE FROM lens_sessions WHERE id = $1`, sid) })
	before := r.blobs.puts
	r.svc.IngestReplay(context.Background(), ch, "ua", ReplayBatch{SessionID: sid.String(), AnonID: "anon-1", Seq: 0, Page: "/", Viewport: "desktop", Events: rrweb(r.t, time.Now(), 5)}, uuid.Nil)
	_, chunks := sessionRow(r.t, r.conn, sid)
	if (chunks == 1) != (r.blobs.puts == before+1) {
		r.t.Fatalf("a chunk left %d rows and %d objects - the two must go together", chunks, r.blobs.puts-before)
	}
	if chunks == 0 {
		var sessions int
		if err := r.conn.QueryRow(`SELECT count(*) FROM lens_sessions WHERE id = $1`, sid).Scan(&sessions); err != nil || sessions != 0 {
			r.t.Fatalf("a dropped chunk left its session row behind (%d, %v)", sessions, err)
		}
	}
	return chunks == 1
}

type replayRig struct {
	t     *testing.T
	conn  *sql.DB
	svc   *Service
	blobs *memBlobs
}

func newReplayRig(t *testing.T, settings map[string]string) replayRig {
	t.Helper()
	conn := lensDB(t)
	svc, blobs := lensService(t, conn, stubSettings{values: settings})
	return replayRig{t: t, conn: conn, svc: svc, blobs: blobs}
}

func (r replayRig) channel() uuid.UUID {
	ch := uuid.New()
	r.t.Cleanup(func() { _, _ = r.conn.Exec(`DELETE FROM lens_replay_usage WHERE channel_id = $1`, ch) })
	return ch
}

// A chunk is at most 5 MiB and a session at most 1,000 chunks, but nothing bounded how many sessions a channel was sent
func TestAChannelsReplayStopsAtItsDailyCeiling(t *testing.T) {
	r := newReplayRig(t, map[string]string{cfgReplayDailyMB: "1"})
	ch := r.channel()

	// A few bytes short of the megabyte: this chunk is stored, counted, and takes the day over
	seedReplayUsage(t, r.conn, ch, 0, mib-10)
	if !r.chunk(ch) {
		t.Fatal("a chunk under the ceiling was dropped")
	}
	if used := replayUsage(t, r.conn, ch); used <= mib-10 || used < mib {
		t.Fatalf("the day's count is %d after the chunk, want its stored size added", used)
	}
	for range 3 {
		if r.chunk(ch) {
			t.Fatal("a chunk was stored with the channel at its daily ceiling")
		}
	}
	// The count is of what was stored: dropped chunks add nothing
	if used, objects := replayUsage(t, r.conn, ch), int64(0); used > mib+mib/2 {
		t.Errorf("the day's count grew to %d on dropped chunks (%d)", used, objects)
	}

	// Another channel has a day of its own
	if other := r.channel(); !r.chunk(other) {
		t.Error("one channel at its ceiling stopped another's recordings")
	}
}

// The count starts again at midnight UTC: what was stored on an earlier day is not held against today
func TestYesterdaysReplayDoesNotCountToday(t *testing.T) {
	r := newReplayRig(t, map[string]string{cfgReplayDailyMB: "1"})
	ch := r.channel()
	seedReplayUsage(t, r.conn, ch, 1, 50*mib)
	if !r.chunk(ch) {
		t.Fatal("a chunk was dropped for what the channel stored yesterday")
	}
	if used := replayUsage(t, r.conn, ch); used == 0 || used >= mib {
		t.Errorf("today's count is %d, want only this chunk's", used)
	}
}

func TestAReplayCeilingOfZeroIsNoLimit(t *testing.T) {
	r := newReplayRig(t, map[string]string{cfgReplayDailyMB: "0"})
	ch := r.channel()
	seedReplayUsage(t, r.conn, ch, 0, 900000*mib)
	if !r.chunk(ch) {
		t.Fatal("a chunk was dropped with the ceiling set to 0")
	}
}

// With nothing set the ceiling is 5 GiB, and a setting that cannot be read is that default rather than no limit
func TestTheReplayCeilingDefaultsTo5GiB(t *testing.T) {
	r := newReplayRig(t, map[string]string{})
	under, at := r.channel(), r.channel()
	seedReplayUsage(t, r.conn, under, 0, DefaultReplayDailyMB*mib-1)
	seedReplayUsage(t, r.conn, at, 0, DefaultReplayDailyMB*mib)
	if !r.chunk(under) {
		t.Error("a chunk a byte under 5 GiB was dropped")
	}
	if r.chunk(at) {
		t.Error("a chunk was stored at 5 GiB with no ceiling set")
	}
	if DefaultReplayDailyMB != 5120 {
		t.Errorf("the default is %d MB, want 5120", DefaultReplayDailyMB)
	}
}

// Only today's count is read, so the job that prunes Lens drops the days behind it
func TestOldReplayCountsArePruned(t *testing.T) {
	r := newReplayRig(t, map[string]string{})
	ch := r.channel()
	for _, daysAgo := range []int{0, 3, 7, 8, 30} {
		seedReplayUsage(t, r.conn, ch, daysAgo, mib)
	}
	if _, err := r.svc.PruneReplayUsage(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	var kept int
	if err := r.conn.QueryRow(`SELECT count(*) FROM lens_replay_usage WHERE channel_id = $1`, ch).Scan(&kept); err != nil || kept != 3 {
		t.Errorf("%d days kept (%v), want today and the week behind it: 3 of the 5", kept, err)
	}
}

type snapshotRig struct {
	replayRig
}

func newSnapshotRig(t *testing.T, settings map[string]string) snapshotRig {
	return snapshotRig{newReplayRig(t, settings)}
}

func (r snapshotRig) channel() uuid.UUID {
	ch := uuid.New()
	r.t.Cleanup(func() { _, _ = r.conn.Exec(`DELETE FROM lens_page_snapshots WHERE channel_id = $1`, ch) })
	return ch
}

// A backdrop for a page in a state, in a layout
func (r snapshotRig) snapshot(ch uuid.UUID, page, state, layout string) (stored bool) {
	r.t.Helper()
	before := r.blobs.puts
	r.svc.Ingest(context.Background(), ch, "anon-1", analytics.Hit{}, Batch{Events: []Event{
		{Type: "snapshot", PageKey: page, State: state, Viewport: "desktop", LayoutHash: layout, HTML: `{"n":1}`, Width: 1200, Height: 900},
	}}, uuid.Nil)
	return r.blobs.puts == before+1
}

func (r snapshotRig) rows(ch uuid.UUID) (pages, layouts int) {
	r.t.Helper()
	if err := r.conn.QueryRow(`SELECT count(DISTINCT (page_key, state_key)), count(*) FROM lens_page_snapshots WHERE channel_id = $1`, ch).Scan(&pages, &layouts); err != nil {
		r.t.Fatal(err)
	}
	return pages, layouts
}

// A page keeps 20 layouts per state, but page keys and states are the sender's own strings, so pages were without number
func TestAChannelsSnapshotsStopAtItsPageCeiling(t *testing.T) {
	r := newSnapshotRig(t, map[string]string{cfgSnapshotMaxPages: "3"})
	ch := r.channel()

	for _, page := range []string{"/a", "/b", "/c"} {
		if !r.snapshot(ch, page, "", "l1") {
			t.Fatalf("the backdrop for %s was dropped under the ceiling", page)
		}
	}
	for i := range 5 {
		if r.snapshot(ch, fmt.Sprintf("/made-up-%d", i), "", "l1") {
			t.Fatal("a page the channel had no backdrop for got one at the ceiling")
		}
	}
	// A state is the sender's string too: a known page in a state it was never captured in is one more
	if r.snapshot(ch, "/a", "menu-open", "l1") {
		t.Fatal("a known page in a new state got a backdrop at the ceiling")
	}
	if pages, layouts := r.rows(ch); pages != 3 || layouts != 3 {
		t.Fatalf("%d pages in %d rows, want the three and nothing for the rest", pages, layouts)
	}

	// The pages it has go on being updated: a new layout, and a known one seen again
	if !r.snapshot(ch, "/a", "", "l2") {
		t.Error("a new layout of a page the channel has was dropped at the ceiling")
	}
	if r.snapshot(ch, "/b", "", "l1") {
		t.Error("a layout already stored was uploaded again")
	}
	if pages, layouts := r.rows(ch); pages != 3 || layouts != 4 {
		t.Errorf("%d pages in %d rows, want three pages and the new layout", pages, layouts)
	}

	// Another channel has a ceiling of its own
	if other := r.channel(); !r.snapshot(other, "/made-up", "", "l1") {
		t.Error("one channel at its ceiling stopped another's backdrops")
	}
}

// Raising the limit applies at once, though the channel was just found full
func TestARaisedPageCeilingAppliesAtOnce(t *testing.T) {
	settings := map[string]string{cfgSnapshotMaxPages: "1"}
	r := newSnapshotRig(t, settings)
	ch := r.channel()
	if !r.snapshot(ch, "/a", "", "l1") || r.snapshot(ch, "/b", "", "l1") {
		t.Fatal("a ceiling of one page did not hold")
	}
	settings[cfgSnapshotMaxPages] = "2"
	if !r.snapshot(ch, "/b", "", "l1") {
		t.Error("a page was dropped after the ceiling was raised to make room for it")
	}
	settings[cfgSnapshotMaxPages] = "0"
	for i := range 4 {
		if !r.snapshot(ch, fmt.Sprintf("/more-%d", i), "", "l1") {
			t.Fatal("a page was dropped with the ceiling set to 0")
		}
	}
}

// A channel found full is remembered as full, so made-up pages cost a lookup each and not a count each - and a page that
// is removed makes room again once that is forgotten
func TestAFullChannelIsNotCountedForEveryMadeUpPage(t *testing.T) {
	r := newSnapshotRig(t, map[string]string{cfgSnapshotMaxPages: "1"})
	ch := r.channel()
	r.snapshot(ch, "/a", "", "l1")
	if r.snapshot(ch, "/b", "", "l1") {
		t.Fatal("a ceiling of one page did not hold")
	}
	if _, full := r.svc.pagesFull.Load(ch); !full {
		t.Fatal("the channel was not remembered as full")
	}
	// Room is made behind its back: still refused while it is remembered, accepted once it is not
	if _, err := r.conn.Exec(`DELETE FROM lens_page_snapshots WHERE channel_id = $1`, ch); err != nil {
		t.Fatal(err)
	}
	if r.snapshot(ch, "/b", "", "l1") {
		t.Fatal("the channel was counted again for a made-up page straight after it was found full")
	}
	r.svc.pagesFull.Delete(ch)
	if !r.snapshot(ch, "/b", "", "l1") {
		t.Error("a page was dropped with room in the channel")
	}
}

func TestTheSnapshotPageCeilingDefaultsTo5000(t *testing.T) {
	if DefaultSnapshotMaxPages != 5000 {
		t.Errorf("the default is %d pages, want 5000", DefaultSnapshotMaxPages)
	}
	if got := (&Service{}).snapshotMaxPages(context.Background(), uuid.New()); got != 5000 {
		t.Errorf("with no settings the ceiling is %d", got)
	}
	if got := lensWithConfig(map[string]string{}).snapshotMaxPages(context.Background(), uuid.New()); got != 5000 {
		t.Errorf("with the setting unreadable the ceiling is %d, want the default rather than no limit", got)
	}
}
