package review

import (
	"bytes"
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/events"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

func (m *mediaFixture) visibility(asset uuid.UUID) string {
	m.t.Helper()
	var v string
	if err := m.conn.QueryRow(`SELECT visibility FROM media_assets WHERE id = $1`, asset).Scan(&v); err != nil {
		m.t.Fatal(err)
	}
	return v
}

func (m *mediaFixture) status(reviewID uuid.UUID) Status {
	m.t.Helper()
	var s string
	if err := m.conn.QueryRow(`SELECT status FROM reviews WHERE id = $1`, reviewID).Scan(&s); err != nil {
		m.t.Fatal(err)
	}
	return Status(s)
}

// The service on a bus of its own, with the subscribers that react to a moderator's decision. Moving the files is not
// theirs: it is done by the time the decision answers
func (m *mediaFixture) moderated() *events.Bus {
	bus := events.NewBus()
	m.svc.SetEventBus(bus)
	RegisterSubscribers(bus, m.svc, false)
	return bus
}

func settle(t *testing.T, bus *events.Bus) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := bus.WaitIdle(ctx); err != nil {
		t.Fatalf("the subscribers did not finish: %v", err)
	}
}

var moderator = auth.Actor{}

// Rejecting a review changed its status and nothing else: its photos stayed at their public addresses for good
func TestRejectingAReviewTakesItsMediaDownAndApprovingPutsItBack(t *testing.T) {
	m := newMediaFixture(t)
	bus := m.moderated()
	customer := m.buyer(m.sku)
	a, b := m.file(m.product), m.file(m.product)
	rev, err := m.submit(customer, m.product, a, b)
	if err != nil {
		t.Fatal(err)
	}
	settle(t, bus)
	if len(m.media.placed) != 0 {
		t.Fatalf("a review waiting for a moderator had its files moved: %v", m.media.placed)
	}

	if _, err := m.svc.RejectReview(on(m.ch), rev.ID, moderator, "no"); err != nil {
		t.Fatal(err)
	}
	settle(t, bus)
	if m.visibility(a) != "private" || m.visibility(b) != "private" {
		t.Errorf("after the rejection the files are %s and %s, want both out of public reach", m.visibility(a), m.visibility(b))
	}

	if _, err := m.svc.ApproveReview(on(m.ch), rev.ID, moderator, "ok after all"); err != nil {
		t.Fatal(err)
	}
	settle(t, bus)
	if m.visibility(a) != "public" || m.visibility(b) != "public" {
		t.Errorf("after the approval the files are %s and %s, want both back", m.visibility(a), m.visibility(b))
	}
	// Approving what is already where it belongs moves nothing
	moves := len(m.media.placed)
	if err := m.svc.PlaceMedia(context.Background(), rev.ID); err != nil || len(m.media.placed) != moves {
		t.Errorf("placing media that is in place: %v, %d moves", err, len(m.media.placed)-moves)
	}
}

// The files have moved by the time the decision answers, with nothing listening: the answer the moderator's page is
// drawn from says where they are, and a rejected photo is not at its address while some subscriber gets to it
func TestADecisionAnswersWithItsMediaAlreadyMoved(t *testing.T) {
	m := newMediaFixture(t)
	customer := m.buyer(m.sku)
	a := m.file(m.product)
	rev, err := m.submit(customer, m.product, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.svc.RejectReview(on(m.ch), rev.ID, moderator, "no"); err != nil {
		t.Fatal(err)
	}
	if got := m.visibility(a); got != "private" {
		t.Fatalf("RejectReview answered with the file still %s", got)
	}
	seen, err := m.svc.GetReviewForModeration(on(m.ch), rev.ID)
	if err != nil || len(seen.Media) != 1 || !seen.Media[0].Private {
		t.Fatalf("the moderator's read straight after: %+v (%v), want the file marked private", seen.Media, err)
	}
	if _, err := m.svc.ApproveReview(on(m.ch), rev.ID, moderator, ""); err != nil {
		t.Fatal(err)
	}
	if got := m.visibility(a); got != "public" {
		t.Fatalf("ApproveReview answered with the file still %s", got)
	}
}

// The moderator's decision is not the move's to undo: it stands, and the job finishes what the moment could not
func TestAFailedMoveKeepsTheDecisionAndTheJobFinishesIt(t *testing.T) {
	m := newMediaFixture(t)
	bus := m.moderated()
	customer := m.buyer(m.sku)
	moves, sticks := m.file(m.product), m.file(m.product)
	rev, err := m.submit(customer, m.product, moves, sticks)
	if err != nil {
		t.Fatal(err)
	}
	m.media.stuck = map[uuid.UUID]bool{sticks: true}

	if _, err := m.svc.RejectReview(on(m.ch), rev.ID, moderator, "no"); err != nil {
		t.Fatalf("the rejection failed with the move: %v", err)
	}
	settle(t, bus)
	if got := m.status(rev.ID); got != StatusRejected {
		t.Fatalf("the review is %s after a move failed, want the rejection kept", got)
	}
	if m.visibility(moves) != "private" || m.visibility(sticks) != "public" {
		t.Fatalf("the files are %s and %s, want the one that could move moved and the other left", m.visibility(moves), m.visibility(sticks))
	}

	// While the store is still down the job says so, and leaves the row for its next run
	if n, err := m.svc.PlaceMediaOutOfPlace(context.Background()); err == nil || n != 0 {
		t.Errorf("the job with the store still down: %d moved, %v - want none and an error to show for it", n, err)
	}
	m.media.stuck = nil
	n, err := m.svc.PlaceMediaOutOfPlace(context.Background())
	if err != nil || n != 1 || m.visibility(sticks) != "private" {
		t.Errorf("the job: %d moved, %v, the file is %s - want the one left behind taken down", n, err, m.visibility(sticks))
	}
	if n, err := m.svc.PlaceMediaOutOfPlace(context.Background()); err != nil || n != 0 {
		t.Errorf("the job with nothing left: %d moved, %v", n, err)
	}
}

// The job is also what takes down the media of reviews rejected before rejecting did that, and what brings back a file
// whose review is no longer rejected. A file that will not move does not hold the others up
func TestTheJobMovesEveryFileThatIsOutOfPlace(t *testing.T) {
	m := newMediaFixture(t)
	rejected := func(n int) []uuid.UUID {
		id := m.id(`INSERT INTO reviews (product_id, guest_name, channel_id, locale, title, status) VALUES ($1, 'G', $2, 'en', 'old', 'rejected') RETURNING id`, m.product, m.ch)
		files := m.files(n)
		for _, f := range files {
			m.exec(`INSERT INTO review_media (review_id, asset_id) VALUES ($1, $2)`, id, f)
		}
		return files
	}
	old := rejected(3)
	stuck := slices.MinFunc(old, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) // the first the job comes to
	m.media.stuck = map[uuid.UUID]bool{stuck: true}

	// A file two reviews share - possible before one review held one file - stays up while either of them is not rejected
	shared := rejected(1)[0]
	approved := m.approved(m.product, m.ch, uuid.Nil, "fine", 0)
	m.exec(`INSERT INTO review_media (review_id, asset_id) VALUES ($1, $2)`, approved, shared)

	// And a file left private under a review that is pending again
	back := m.file(m.product)
	m.exec(`UPDATE media_assets SET visibility = 'private' WHERE id = $1`, back)
	pending := m.id(`INSERT INTO reviews (product_id, guest_name, channel_id, locale, title, status) VALUES ($1, 'G', $2, 'en', 'again', 'pending') RETURNING id`, m.product, m.ch)
	m.exec(`INSERT INTO review_media (review_id, asset_id) VALUES ($1, $2)`, pending, back)

	n, err := m.svc.PlaceMediaOutOfPlace(context.Background())
	if err == nil || n != 3 {
		t.Errorf("the job: %d moved, %v - want the three that can move, and the one that cannot reported", n, err)
	}
	for _, f := range old {
		want := "private"
		if f == stuck {
			want = "public"
		}
		if got := m.visibility(f); got != want {
			t.Errorf("a rejected review's file is %s, want %s", got, want)
		}
	}
	if got := m.visibility(shared); got != "public" {
		t.Errorf("a file an approved review shows is %s because another review of it was rejected", got)
	}
	if got := m.visibility(back); got != "public" {
		t.Errorf("a pending review's file is %s, want it back", got)
	}
}

// With no private store there is nowhere to take a file, and the rejection is all that happens
func TestWithNoPrivateStoreARejectedReviewsMediaStaysWhereItIs(t *testing.T) {
	m := newMediaFixture(t)
	m.media.noVault = true
	bus := m.moderated()
	customer := m.buyer(m.sku)
	a := m.file(m.product)
	rev, err := m.submit(customer, m.product, a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.svc.RejectReview(on(m.ch), rev.ID, moderator, "no"); err != nil {
		t.Fatal(err)
	}
	settle(t, bus)
	if got := m.status(rev.ID); got != StatusRejected || m.visibility(a) != "public" {
		t.Errorf("the review is %s and its file %s, want rejected with the file left alone", got, m.visibility(a))
	}
}
