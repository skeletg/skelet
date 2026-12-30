package outbox

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	dbsqlc "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog/applogtest"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
)

// Every subsystem's "durable, at-least-once" promise is this relay: order emails, search indexing, webhooks, referral payouts.
// The failure modes are both expensive - a row claimed but never dispatched loses the event for good, and a row dispatched twice bills, mails or pays twice

type dbProbe struct {
	Kind string `json:"kind"` // a per-test event type, so a shared database can't cross-wire the assertions
	Note string `json:"note"`
}

func (p *dbProbe) Type() string { return p.Kind }

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	return testdb.Require(t)
}

type relay struct {
	*Outbox
	conn *sql.DB
	bus  *events.Bus
	kind string

	mu    sync.Mutex
	seen  []*dbProbe
	times []time.Time
	ids   []uuid.UUID
}

func newRelay(t *testing.T, conn *sql.DB) *relay {
	t.Helper()
	r := &relay{conn: conn, bus: events.NewBus(), kind: "outbox.dbprobe." + uuid.NewString()}
	r.Outbox = New(dbsqlc.New(conn), r.bus)
	r.RegisterType(r.kind, func() events.Event { return &dbProbe{} })
	r.bus.Subscribe(r.kind, func(ctx context.Context, e events.Event) error {
		p, ok := e.(*dbProbe)
		if !ok {
			t.Errorf("handler got %T, want *dbProbe", e)
			return nil
		}
		at, _ := events.EmittedAt(ctx)
		id, _ := events.OutboxID(ctx)
		r.mu.Lock()
		r.seen, r.times, r.ids = append(r.seen, p), append(r.times, at), append(r.ids, id)
		r.mu.Unlock()
		return nil
	})
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM event_outbox WHERE event_type = $1`, r.kind) })
	return r
}

func (r *relay) delivered() []*dbProbe {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*dbProbe(nil), r.seen...)
}

// Enqueue writes through the caller's transaction, so the commit decision belongs to the test
func (r *relay) enqueue(t *testing.T, note string, commit bool) {
	t.Helper()
	sqlTx, err := r.conn.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := r.Enqueue(context.Background(), sqlTx, &dbProbe{Kind: r.kind, Note: note}); err != nil {
		_ = sqlTx.Rollback()
		t.Fatalf("Enqueue: %v", err)
	}
	if commit {
		if err := sqlTx.Commit(); err != nil {
			t.Fatalf("commit: %v", err)
		}
		return
	}
	if err := sqlTx.Rollback(); err != nil {
		t.Fatalf("rollback: %v", err)
	}
}

// Writes a row directly, for the states a healthy Enqueue can never produce
func (r *relay) insertRaw(t *testing.T, eventType, payload string, attempts int) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := r.conn.QueryRow(
		`INSERT INTO event_outbox (event_type, payload, attempts) VALUES ($1, $2::jsonb, $3) RETURNING id`,
		eventType, payload, attempts).Scan(&id); err != nil {
		t.Fatalf("insert raw row: %v", err)
	}
	t.Cleanup(func() { _, _ = r.conn.Exec(`DELETE FROM event_outbox WHERE id = $1`, id) })
	return id
}

func (r *relay) rowState(t *testing.T, id uuid.UUID) (attempts int, delivered bool) {
	t.Helper()
	var deliveredAt sql.NullTime
	if err := r.conn.QueryRow(`SELECT attempts, delivered_at FROM event_outbox WHERE id = $1`, id).
		Scan(&attempts, &deliveredAt); err != nil {
		t.Fatalf("read row state: %v", err)
	}
	return attempts, deliveredAt.Valid
}

// When the row died and with what, if it did
func (r *relay) rowDeath(t *testing.T, id uuid.UUID) (dead bool, lastError string) {
	t.Helper()
	var deadAt sql.NullTime
	var said sql.NullString
	if err := r.conn.QueryRow(`SELECT dead_at, last_error FROM event_outbox WHERE id = $1`, id).Scan(&deadAt, &said); err != nil {
		t.Fatalf("read row death: %v", err)
	}
	return deadAt.Valid, said.String
}

// An event type whose one subscriber always fails with what it is given to say
func (r *relay) failingType(t *testing.T, say string) string {
	t.Helper()
	kind := "outbox.failing." + uuid.NewString()
	r.RegisterType(kind, func() events.Event { return &dbProbe{} })
	r.bus.Subscribe(kind, func(context.Context, events.Event) error { return errors.New(say) })
	t.Cleanup(func() { _, _ = r.conn.Exec(`DELETE FROM event_outbox WHERE event_type = $1`, kind) })
	return kind
}

func (r *relay) rowsOfKind(t *testing.T) int {
	t.Helper()
	var n int
	if err := r.conn.QueryRow(`SELECT count(*) FROM event_outbox WHERE event_type = $1`, r.kind).Scan(&n); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return n
}

func TestEnqueueLivesAndDiesWithTheCallersTransaction(t *testing.T) {
	// This is the whole point of an outbox: the event and the state change it describes commit
	// together, so a rolled-back order can never leave a "your order shipped" event behind
	conn := testDB(t)
	r := newRelay(t, conn)

	r.enqueue(t, "rolled back", false)
	if n := r.rowsOfKind(t); n != 0 {
		t.Errorf("%d rows survived a rollback", n)
	}
	r.enqueue(t, "committed", true)
	if n := r.rowsOfKind(t); n != 1 {
		t.Errorf("rows after commit = %d, want 1", n)
	}
}

func TestADrainHandsSubscribersTheSameEventThenMarksTheRow(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	r.enqueue(t, "hello", true)

	r.DrainPending(context.Background())

	got := r.delivered()
	if len(got) != 1 || got[0].Note != "hello" {
		t.Fatalf("handler saw %+v, want one event carrying its payload", got)
	}
	var id uuid.UUID
	if err := conn.QueryRow(`SELECT id FROM event_outbox WHERE event_type = $1`, r.kind).Scan(&id); err != nil {
		t.Fatalf("find row: %v", err)
	}
	attempts, delivered := r.rowState(t, id)
	if !delivered {
		t.Error("the row is still undelivered, so it will replay once the lease expires")
	}
	if attempts != 1 {
		t.Errorf("attempts = %d, want the single claim counted", attempts)
	}
}

func TestADeliveredRowIsNeverClaimedAgain(t *testing.T) {
	// The relay polls every second for the life of the process, so leases expire constantly - what stops a delivered row coming back round is
	// the delivered_at guard, not the lease clock, and without it every order confirmation the store ever sent would go out again
	conn := testDB(t)
	r := newRelay(t, conn)
	r.enqueue(t, "once", true)

	r.DrainPending(context.Background())
	if got := r.delivered(); len(got) != 1 {
		t.Fatalf("handler fired %d times on the first drain, want once", len(got))
	}
	// Expiring the lease by hand is what the passage of time does in production
	if _, err := conn.Exec(
		`UPDATE event_outbox SET next_attempt_at = NOW() - interval '1 hour' WHERE event_type = $1`, r.kind,
	); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	for range 3 {
		r.DrainPending(context.Background())
	}
	if got := r.delivered(); len(got) != 1 {
		t.Errorf("handler fired %d times once the lease lapsed, want the delivered row left alone", len(got))
	}
}

func TestTheEventTimeSurvivesToTheHandler(t *testing.T) {
	// Handlers derive dedupe keys and reporting buckets from the emit time - taking "now" at dispatch
	// would give a replayed row a different identity than the original delivery
	conn := testDB(t)
	r := newRelay(t, conn)
	r.enqueue(t, "backdated", true)
	emitted := time.Now().Add(-72 * time.Hour).UTC().Truncate(time.Second)
	if _, err := conn.Exec(`UPDATE event_outbox SET created_at = $1 WHERE event_type = $2`, emitted, r.kind); err != nil {
		t.Fatalf("backdate: %v", err)
	}

	r.DrainPending(context.Background())

	r.mu.Lock()
	times := append([]time.Time(nil), r.times...)
	r.mu.Unlock()
	if len(times) != 1 {
		t.Fatalf("handler fired %d times, want once", len(times))
	}
	if !times[0].UTC().Truncate(time.Second).Equal(emitted) {
		t.Errorf("handler saw emit time %v, want the row's created_at %v", times[0].UTC(), emitted)
	}
}

func TestTwoIdenticalRowsReachTheHandlerAsTwoRows(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	r.enqueue(t, "same", true)
	r.enqueue(t, "same", true)

	r.DrainPending(context.Background())

	r.mu.Lock()
	ids := append([]uuid.UUID(nil), r.ids...)
	r.mu.Unlock()
	if len(ids) != 2 || ids[0] == uuid.Nil || ids[0] == ids[1] {
		t.Fatalf("handler saw outbox ids %v, want each row's own - identical rows would share a webhook dedupe key", ids)
	}
}

func TestOverlappingRelaysDoNotDoubleDeliver(t *testing.T) {
	// Every replica polls on its own timer, and a slow tick overlaps the next one - without SKIP LOCKED
	// exclusion each row would be dispatched once per claimer
	conn := testDB(t)
	r := newRelay(t, conn)
	const rows = 20
	for range rows {
		r.enqueue(t, "burst", true)
	}

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { r.DrainPending(context.Background()) })
	}
	wg.Wait()

	if got := r.delivered(); len(got) != rows {
		t.Errorf("handler fired %d times for %d rows across four concurrent relays", len(got), rows)
	}
}

func TestABurstLargerThanOneBatchIsFullyDrained(t *testing.T) {
	// A claim takes at most claimBatchSize rows, so stopping after one batch would leave the rest
	// waiting a poll interval each - a flash sale's events would trickle out over minutes
	conn := testDB(t)
	r := newRelay(t, conn)
	rows := claimBatchSize + 10
	for range rows {
		r.enqueue(t, "flood", true)
	}

	r.DrainPending(context.Background())

	if got := r.delivered(); len(got) != rows {
		t.Errorf("handler fired %d times, want all %d rows drained in one pass", len(got), rows)
	}
}

func TestAnUndispatchableRowRetriesThenDiesRatherThanPoisoningTheQueue(t *testing.T) {
	// A row nothing can decode - a plugin's type after the plugin is gone, or a payload from an older schema - must not be given up on its first miss (a redeploy may fix it) and must not be retried forever either, since the claim batch is ordered oldest-first and a permanent failure at the head would starve everything behind it
	conn := testDB(t)
	r := newRelay(t, conn)

	for name, tc := range map[string]struct {
		eventType    string
		payload      string
		attempts     int
		wantDead     bool
		wantAttempts int
		wantSaid     string
	}{
		"an unregistered type, first misses": {"outbox.gone." + uuid.NewString(), `{}`, 0, false, 1, ""},
		"an unregistered type, out of tries": {"outbox.gone." + uuid.NewString(), `{}`, maxAttempts - 1, true, maxAttempts, "no decoder is registered for the event type"},
		"a payload that will not decode":     {r.kind, `"not an object"`, maxAttempts - 1, true, maxAttempts, "the payload could not be decoded: "},
	} {
		t.Run(name, func(t *testing.T) {
			id := r.insertRaw(t, tc.eventType, tc.payload, tc.attempts)
			r.DrainPending(context.Background())

			attempts, delivered := r.rowState(t, id)
			if delivered {
				t.Error("the row is marked delivered, which it never was")
			}
			if attempts != tc.wantAttempts {
				t.Errorf("attempts = %d, want %d", attempts, tc.wantAttempts)
			}
			dead, said := r.rowDeath(t, id)
			if dead != tc.wantDead || !strings.HasPrefix(said, tc.wantSaid) || (tc.wantSaid == "") != (said == "") {
				t.Errorf("dead = %v saying %q, want %v saying %q", dead, said, tc.wantDead, tc.wantSaid)
			}
		})
	}
	if got := r.delivered(); len(got) != 0 {
		t.Errorf("handler fired %d times on rows it could never decode", len(got))
	}
}

func TestALeasedRowIsInvisibleUntilTheLeaseExpires(t *testing.T) {
	// The lease is what keeps a dispatch that is still running from being restarted underneath itself,
	// and it is also the retry timer for anything that failed
	conn := testDB(t)
	r := newRelay(t, conn)
	id := r.insertRaw(t, "outbox.gone."+uuid.NewString(), `{}`, 0)

	r.DrainPending(context.Background())
	if attempts, _ := r.rowState(t, id); attempts != 1 {
		t.Fatalf("attempts = %d after the first claim, want 1", attempts)
	}
	r.DrainPending(context.Background())
	if attempts, _ := r.rowState(t, id); attempts != 1 {
		t.Errorf("attempts = %d, want the leased row skipped by the second drain", attempts)
	}

	// Expiring the lease by hand rather than waiting out leaseSeconds
	if _, err := conn.Exec(`UPDATE event_outbox SET next_attempt_at = NOW() - interval '1 second' WHERE id = $1`, id); err != nil {
		t.Fatalf("expire lease: %v", err)
	}
	r.DrainPending(context.Background())
	if attempts, _ := r.rowState(t, id); attempts != 2 {
		t.Errorf("attempts = %d after the lease expired, want the row re-claimed", attempts)
	}
}

func TestDeliveredRowsAreSweptOnlyOnceTheyAreOldEnough(t *testing.T) {
	// The sweeper keeps the table from growing forever, but taking a freshly delivered row would
	// destroy the only record that the event was already handled
	conn := testDB(t)
	r := newRelay(t, conn)
	queries := dbsqlc.New(conn)
	ctx := context.Background()

	fresh := r.insertRaw(t, r.kind, `{}`, 1)
	stale := r.insertRaw(t, r.kind, `{}`, 1)
	undelivered := r.insertRaw(t, r.kind, `{}`, 1)
	for _, id := range []uuid.UUID{fresh, stale} {
		if err := queries.MarkOutboxDelivered(ctx, id); err != nil {
			t.Fatalf("mark delivered: %v", err)
		}
	}
	if _, err := conn.Exec(
		`UPDATE event_outbox SET delivered_at = NOW() - $1::interval WHERE id = $2`,
		"48 hours", stale); err != nil {
		t.Fatalf("age the stale row: %v", err)
	}

	if _, err := queries.DeleteDeliveredOutboxBefore(ctx, time.Now().Add(-deliveredRetention)); err != nil {
		t.Fatalf("sweep: %v", err)
	}

	for name, tc := range map[string]struct {
		id       uuid.UUID
		wantGone bool
	}{
		"delivered long ago":     {stale, true},
		"delivered just now":     {fresh, false},
		"never delivered at all": {undelivered, false},
	} {
		t.Run(name, func(t *testing.T) {
			var n int
			if err := conn.QueryRow(`SELECT count(*) FROM event_outbox WHERE id = $1`, tc.id).Scan(&n); err != nil {
				t.Fatalf("read back: %v", err)
			}
			if gone := n == 0; gone != tc.wantGone {
				t.Errorf("swept = %v, want %v", gone, tc.wantGone)
			}
		})
	}
}

// A subscriber failure waited out the whole ten-minute lease - a two-second mail outage delayed the retry by ten minutes
func TestAFailedDeliveryRetriesOnABackoffNotTheLease(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	failing := "outbox.failing." + uuid.NewString()
	r.RegisterType(failing, func() events.Event { return &dbProbe{} })
	r.bus.Subscribe(failing, func(context.Context, events.Event) error { return errors.New("smtp down") })
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM event_outbox WHERE event_type = $1`, failing) })
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Enqueue(context.Background(), tx, &dbProbe{Kind: failing}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	r.DrainPending(context.Background())
	var wait float64
	if err := conn.QueryRow(`SELECT EXTRACT(EPOCH FROM next_attempt_at - NOW()) FROM event_outbox WHERE event_type = $1`, failing).Scan(&wait); err != nil {
		t.Fatal(err)
	}
	if wait < 20 || wait > 40 {
		t.Fatalf("the retry is due in %.0fs, want about %s", wait, firstRetry)
	}
}

func TestRetryDelayDoublesUpToTheLease(t *testing.T) {
	for attempts, want := range map[int32]time.Duration{
		1: 30 * time.Second, 2: time.Minute, 3: 2 * time.Minute, 5: 8 * time.Minute, 6: leaseSeconds * time.Second, 9: leaseSeconds * time.Second,
	} {
		if got := retryDelay(attempts); got != want {
			t.Errorf("retryDelay(%d) = %s, want %s", attempts, got, want)
		}
	}
}

// The relay is the only witness when a subscriber of a committed event fails: the line has to say which event, which
// row and which attempt, at Error, so the reporter hears of it before the row is dropped
func TestAFailedSubscriberIsLoggedAtErrorWithTheEventItsRowAndTheAttempt(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	log := applogtest.Capture(t)
	failing := "outbox.failing." + uuid.NewString()
	r.RegisterType(failing, func() events.Event { return &dbProbe{} })
	r.bus.Subscribe(failing, func(context.Context, events.Event) error { return errors.New("smtp down") })
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM event_outbox WHERE event_type = $1`, failing) })
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Enqueue(context.Background(), tx, &dbProbe{Kind: failing}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	r.DrainPending(context.Background())

	var row uuid.UUID
	var attempts int
	if err := conn.QueryRow(`SELECT id, attempts FROM event_outbox WHERE event_type = $1`, failing).Scan(&row, &attempts); err != nil {
		t.Fatal(err)
	}
	recs := log.Named("outbox: subscriber failed, the event is replayed")
	if len(recs) != 1 {
		t.Fatalf("want one line, got:\n%s", log)
	}
	rec := recs[0]
	if rec.Level != slog.LevelError || rec.Text("event_type") != failing || rec.Text("outbox_row") != row.String() || rec.Text("attempt") != strconv.Itoa(attempts) || !strings.Contains(rec.Text("err"), "smtp down") {
		t.Fatalf("the line does not say which event, row and attempt failed, and why (row %s, attempt %d): %+v", row, attempts, rec)
	}
}

// A row given up on after its last attempt is a committed event whose side effects are abandoned
func TestADeadRowIsLoggedAtErrorWithTheEventItsRowAndTheAttempt(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	log := applogtest.Capture(t)
	unknown := "outbox.nodecoder." + uuid.NewString()
	id := r.insertRaw(t, unknown, `{}`, maxAttempts)

	r.DrainPending(context.Background())

	recs := log.Named("outbox: event is dead after its last attempt")
	if len(recs) != 1 {
		t.Fatalf("want one line, got:\n%s", log)
	}
	rec := recs[0]
	if rec.Level != slog.LevelError || rec.Text("event_type") != unknown || rec.Text("outbox_row") != id.String() || rec.Text("attempt") == "" ||
		rec.Text("reason") != "no decoder is registered for the event type" {
		t.Fatalf("the line does not say which event and row died, after which attempt, and why: %+v", rec)
	}
}

// What a subscriber logs while it handles a row says which row it was handling, without the subscriber knowing:
// the relay puts the event, the row, the attempt and a run id on the context it hands over
func TestASubscribersOwnLinesSayWhichRowTheyAreAbout(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	log := applogtest.Capture(t)
	failing := "outbox.failing." + uuid.NewString()
	r.RegisterType(failing, func() events.Event { return &dbProbe{} })
	r.bus.Subscribe(failing, func(ctx context.Context, _ events.Event) error {
		slog.WarnContext(ctx, "inside the subscriber")
		return errors.New("smtp down")
	})
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM event_outbox WHERE event_type = $1`, failing) })
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Enqueue(context.Background(), tx, &dbProbe{Kind: failing}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}

	r.DrainPending(context.Background())

	var row uuid.UUID
	if err := conn.QueryRow(`SELECT id FROM event_outbox WHERE event_type = $1`, failing).Scan(&row); err != nil {
		t.Fatal(err)
	}
	inside, relayed := log.Named("inside the subscriber"), log.Named("outbox: subscriber failed, the event is replayed")
	if len(inside) != 1 || len(relayed) != 1 {
		t.Fatalf("want the subscriber's line and the relay's, got:\n%s", log)
	}
	in := inside[0]
	if in.Text("event_type") != failing || in.Text("outbox_row") != row.String() || in.Text("attempt") == "" || in.Text("run") != "outbox" || in.Text("run_id") == "" {
		t.Fatalf("the subscriber's line does not say which row it was handling: %+v", in)
	}
	if relayed[0].Text("run_id") != in.Text("run_id") {
		t.Fatalf("the relay's line and the subscriber's are not tied by one run id: %+v and %+v", relayed[0], in)
	}
}

// An event written while a request is served keeps that request's id: on the row, and on every line the relay and the
// subscribers write about it afterwards - so the id a shopper quotes finds the email that never went out
func TestAnEventRemembersTheRequestThatWroteIt(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	log := applogtest.Capture(t)
	failing := "outbox.failing." + uuid.NewString()
	r.RegisterType(failing, func() events.Event { return &dbProbe{} })
	r.bus.Subscribe(failing, func(ctx context.Context, _ events.Event) error {
		slog.WarnContext(ctx, "inside the subscriber")
		return errors.New("smtp down")
	})
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM event_outbox WHERE event_type = $1`, failing) })

	request := "req-" + uuid.NewString()
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Enqueue(applog.WithRequestID(context.Background(), request), tx, &dbProbe{Kind: failing}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var stored sql.NullString
	if err := conn.QueryRow(`SELECT request_id FROM event_outbox WHERE event_type = $1`, failing).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored.String != request {
		t.Fatalf("the row holds request id %q, want %q", stored.String, request)
	}

	r.DrainPending(context.Background()) // the relay's own context knows nothing of the request

	inside, relayed := log.Named("inside the subscriber"), log.Named("outbox: subscriber failed, the event is replayed")
	if len(inside) != 1 || len(relayed) != 1 {
		t.Fatalf("want the subscriber's line and the relay's, got:\n%s", log)
	}
	for _, rec := range []applogtest.Record{inside[0], relayed[0]} {
		if rec.Text("request_id") != request {
			t.Fatalf("%q is not logged under the request that wrote the event: %+v", rec.Message, rec)
		}
		if rec.Text("run_id") != "" {
			t.Fatalf("%q has a run id as well as a request id - the request's is the one to search by: %+v", rec.Message, rec)
		}
	}
}

// An event no request was behind - a job's, a worker's - stores no id rather than an empty one
func TestAnEventWrittenOutsideARequestStoresNoRequestID(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	kind := "outbox.quiet." + uuid.NewString()
	r.RegisterType(kind, func() events.Event { return &dbProbe{} })
	t.Cleanup(func() { _, _ = conn.Exec(`DELETE FROM event_outbox WHERE event_type = $1`, kind) })
	tx, err := conn.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Enqueue(context.Background(), tx, &dbProbe{Kind: kind}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var stored sql.NullString
	if err := conn.QueryRow(`SELECT request_id FROM event_outbox WHERE event_type = $1`, kind).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored.Valid {
		t.Fatalf("want NULL, the row holds %q", stored.String)
	}
}

// The heart of the dead state. An event whose subscribers failed to the last attempt used to be marked delivered: it read as handled, kept nothing of
// why it was not, and could not be told from one that was. It is kept as dead, with what the subscriber said, the alert fires, and one Error record
// under the request that wrote it says which event, which row and after which attempt
func TestAnEventThatExhaustsItsAttemptsIsKeptAsDeadWithItsError(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	failing := r.failingType(t, "smtp: 451 try again later")
	var alerted []string
	r.SetDeadAlert(func(_ context.Context, eventType string, rowID uuid.UUID, reason string) {
		alerted = append(alerted, eventType+" "+rowID.String()+" "+reason)
	})
	var id uuid.UUID
	if err := conn.QueryRow(`INSERT INTO event_outbox (event_type, payload, attempts, request_id) VALUES ($1, jsonb_build_object('kind', $1::text), $2, 'req-that-wrote-it') RETURNING id`,
		failing, maxAttempts-1).Scan(&id); err != nil {
		t.Fatal(err)
	}
	log := applogtest.Capture(t)

	r.DrainPending(context.Background())

	attempts, delivered := r.rowState(t, id)
	dead, said := r.rowDeath(t, id)
	if !dead || delivered || attempts != maxAttempts {
		t.Fatalf("dead = %v, delivered = %v, attempts = %d: want dead, not delivered, after %d attempts", dead, delivered, attempts, maxAttempts)
	}
	if !strings.Contains(said, "subscribers kept failing") || !strings.Contains(said, "smtp: 451 try again later") {
		t.Errorf("last_error = %q, want what the subscriber said", said)
	}
	if len(alerted) != 1 || !strings.HasPrefix(alerted[0], failing+" "+id.String()+" subscribers kept failing") {
		t.Errorf("alerts: %v, want one for the row", alerted)
	}
	recs := log.Named("outbox: event is dead after its last attempt")
	if len(recs) != 1 {
		t.Fatalf("want one record of the death, got:\n%s", log)
	}
	rec := recs[0]
	if rec.Level != slog.LevelError || rec.Text("event_type") != failing || rec.Text("outbox_row") != id.String() ||
		rec.Text("attempt") != strconv.Itoa(maxAttempts) || rec.Text("request_id") != "req-that-wrote-it" {
		t.Errorf("the record does not say which event, row, attempt and request: %+v", rec)
	}
}

// Dead is out of the relay's reach: however due the row looks, it is not claimed, its subscribers are not called and its attempts do not move
func TestADeadEventIsNotClaimed(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	id := r.insertRaw(t, r.kind, `{"kind":"x","note":"dead"}`, maxAttempts)
	if _, err := conn.Exec(`UPDATE event_outbox SET dead_at = NOW(), last_error = 'gave up', next_attempt_at = NOW() - interval '1 hour' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}

	for range 3 {
		r.DrainPending(context.Background())
	}

	if got := r.delivered(); len(got) != 0 {
		t.Errorf("a dead event reached its subscribers %d times", len(got))
	}
	if attempts, delivered := r.rowState(t, id); attempts != maxAttempts || delivered {
		t.Errorf("attempts = %d, delivered = %v: a dead row was touched", attempts, delivered)
	}
}

// The sweep that prunes delivered rows after a day leaves a dead one alone: it is the only record that the event is still owed. Ninety days on,
// nobody is going to run it again, and the sweep deletes it and says how many it deleted
func TestADeadEventOutlivesTheDeliveredSweepAndIsDeletedAfterNinetyDays(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	log := applogtest.Capture(t)
	aged := func(days int) uuid.UUID {
		id := r.insertRaw(t, r.kind, `{}`, maxAttempts)
		if _, err := conn.Exec(`UPDATE event_outbox SET dead_at = NOW() - make_interval(days => $1), last_error = 'gave up' WHERE id = $2`, days, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	recent, old, ancient := aged(2), aged(89), aged(91)

	r.sweepDelivered(context.Background())

	exists := func(id uuid.UUID) bool {
		var n int
		if err := conn.QueryRow(`SELECT count(*) FROM event_outbox WHERE id = $1`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	if !exists(recent) || !exists(old) {
		t.Error("a dead event inside its 90 days was deleted: two days dead is long past the delivered rows' one")
	}
	if exists(ancient) {
		t.Error("a dead event 91 days old is still there")
	}
	recs := log.Named("outbox: dead events deleted, nobody ran them again in time")
	if len(recs) != 1 || recs[0].Text("count") != "1" {
		t.Errorf("want one line counting the one deleted, got:\n%s", log)
	}
}

// A row that is still retrying says why: the admin reading the queue should not have to find the log line
func TestAFailedDeliveryKeepsWhatTheSubscriberSaid(t *testing.T) {
	conn := testDB(t)
	r := newRelay(t, conn)
	failing := r.failingType(t, "search index is read-only")
	id := r.insertRaw(t, failing, `{"kind":"`+failing+`"}`, 0) // the probe's type is its kind: without it the event is nobody's, and is delivered to no one

	r.DrainPending(context.Background())

	dead, said := r.rowDeath(t, id)
	if dead || !strings.Contains(said, "search index is read-only") {
		t.Errorf("dead = %v, last_error = %q: want a live row that remembers the failure", dead, said)
	}
}

func TestAStoredErrorIsCutOnARuneBoundary(t *testing.T) {
	long := strings.Repeat("é", maxStoredError) // two bytes each: the cut lands in the middle of one
	got := storedError("x" + long)
	if !got.Valid || len(got.String) > maxStoredError || !utf8.ValidString(got.String) || len(got.String) < maxStoredError-3 {
		t.Errorf("stored %d bytes, valid utf-8 = %v: want at most %d, whole characters", len(got.String), utf8.ValidString(got.String), maxStoredError)
	}
	if short := storedError("smtp down"); short.String != "smtp down" {
		t.Errorf("a short error was changed: %q", short.String)
	}
	if empty := storedError(""); empty.Valid {
		t.Error("no error is stored as an empty string, where NULL says there is none")
	}
}
