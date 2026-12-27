package companyreview

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/customer"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/events"
)

// 9.1, 9.2: a review's whole life is announced as company_review.* and never as a product review's event
func TestACompanyReviewsLifeRaisesItsOwnEventsOnly(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var productReviewEvents atomic.Int32
	for _, eventType := range []string{"review.submitted", "review.approved", "review.rejected"} {
		f.bus.Subscribe(eventType, func(context.Context, events.Event) error {
			productReviewEvents.Add(1)
			return nil
		})
	}
	f.bus.SubscribeSync("review.submitting", 0, func(context.Context, events.Event) error {
		productReviewEvents.Add(1)
		return nil
	})

	ch := f.channel()
	f.collect(ch, SubjectOrder)
	buyer := f.customer(ch)
	order := f.order(ch, buyer, "fulfilled")
	admin := f.admin()
	rev := f.submit(ch, customerAuthor(buyer), SubmitInput{OrderID: &order, Rating: 5, Comment: "Good"})
	if _, err := f.svc.Approve(ctx, rev.ID, admin, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Reply(ctx, rev.ID, admin, "Thanks"); err != nil {
		t.Fatal(err)
	}
	f.submit(ch, customerAuthor(buyer), SubmitInput{OrderID: &order, Rating: 1, Comment: "It broke"})
	if _, err := f.svc.Reject(ctx, rev.ID, admin, ""); err != nil {
		t.Fatal(err)
	}

	submitted, approved, rejected := f.heard(EventSubmitted), f.heard(EventApproved), f.heard(EventRejected)
	if len(submitted) != 2 || len(approved) != 1 || len(rejected) != 1 {
		t.Fatalf("%d submitted, %d approved, %d rejected - want 2, 1 and 1", len(submitted), len(approved), len(rejected))
	}
	for _, e := range append(append(submitted, approved...), rejected...) {
		var said ReviewEvent
		switch ev := e.(type) {
		case *Submitted:
			said = ev.ReviewEvent
		case *Approved:
			said = ev.ReviewEvent
		case *Rejected:
			said = ev.ReviewEvent
		}
		if said.ReviewID != rev.ID || said.ChannelID != ch || said.Subject != SubjectOrder || said.OrderID == nil || *said.OrderID != order || said.OrderNumber == nil || *said.OrderNumber != rev.OrderNumber {
			t.Errorf("%s = %+v, want the review, its channel and its order", e.Type(), said)
		}
		if said.ReviewID == uuid.Nil || said.ChannelID == uuid.Nil || *said.OrderID == uuid.Nil {
			t.Errorf("%s carries an all-zero id: %+v", e.Type(), said)
		}
	}
	if e := rejected[0].(*Rejected); e.Revision != 2 || e.Rating != 1 || e.Status != StatusRejected {
		t.Errorf("the rejected event = %+v, want the edited review as rejected", e)
	}
	if n := productReviewEvents.Load(); n != 0 {
		t.Errorf("%d product-review events were raised for a company review", n)
	}
}

// 7.8: saving a channel's aspects tells the rest of core, so the storefront's copy can be refreshed. A refused save
// changed nothing and says nothing
func TestSavingAspectsAnnouncesItForThatChannel(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, other := f.channel(), f.channel()

	if _, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"en": "Delivery"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SaveAspects(ctx, ch, []AspectInput{{Labels: map[string]string{"de": "Lieferung"}}}); err == nil {
		t.Fatal("an aspect with no label in the default locale was saved")
	}
	heard := f.heard(EventAspectsChanged)
	if len(heard) != 1 {
		t.Fatalf("%d aspects-changed events, want 1 - the refused save announces nothing", len(heard))
	}
	if e, ok := heard[0].(*AspectsChanged); !ok || e.ChannelID != ch || e.EventChannelID() != ch || e.ChannelID == other {
		t.Errorf("the event = %+v, want it for the channel that was saved", heard[0])
	}
}

// 10.2, 10.3: an erased or deleted customer's reviews are deleted in the erasure's own transaction, by the query run
// here. The channel's rating is counted from the rows, so it stops counting them at once, and the package says a
// change happened on that channel so the storefront's copy is refreshed
func TestAnErasedAuthorsReviewsLeaveTheRatingAndAreAnnounced(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch := f.channel()
	f.collect(ch, SubjectOrder)
	admin := f.admin()
	approved := func(author Author, order uuid.UUID, rating int) Review {
		rev := f.submit(ch, author, SubmitInput{OrderID: &order, Rating: rating})
		if _, err := f.svc.Approve(ctx, rev.ID, admin, ""); err != nil {
			t.Fatal(err)
		}
		return rev
	}
	erased, stays := f.customer(ch), f.customer(ch)
	approved(customerAuthor(erased), f.order(ch, erased, "fulfilled"), 1)
	guestEmail := "guest-" + uuid.NewString()[:8] + "@example.invalid"
	guestOrder := f.guestOrder(ch, guestEmail, "fulfilled")
	approved(guestAuthor(guestEmail), guestOrder, 2)
	kept := approved(customerAuthor(stays), f.order(ch, stays, "fulfilled"), 5)

	if s, err := f.svc.Summary(ctx, ch); err != nil || s.Count != 3 {
		t.Fatalf("summary before the erasure = %+v, %v - want 3 reviews", s, err)
	}
	// What customer's scrubPersonalData runs for a customer erased with this address
	n, err := db.New(f.conn).DeleteCompanyReviewsOfAuthor(ctx, db.DeleteCompanyReviewsOfAuthorParams{CustomerID: erased, ChannelID: ch, Email: guestEmail})
	if err != nil || n != 2 {
		t.Fatalf("deleted %d reviews (%v), want the customer's and the guest one under the address", n, err)
	}
	s, err := f.svc.Summary(ctx, ch)
	if err != nil || s.Count != 1 || s.Average == nil || *s.Average != 5 || s.Distribution != [5]int{0, 0, 0, 0, 1} {
		t.Errorf("summary after the erasure = %+v, %v - want only the other customer's 5", s, err)
	}
	if list, total, err := f.svc.PublicList(ctx, ch, 0, 0); err != nil || total != 1 || len(list) != 1 || list[0].ID != kept.ID {
		t.Errorf("public list after the erasure = %d of %d (%v), want the other customer's review", len(list), total, err)
	}
	// An address proves nothing on another channel, and no address at all matches nobody's
	if n, err := db.New(f.conn).DeleteCompanyReviewsOfAuthor(ctx, db.DeleteCompanyReviewsOfAuthorParams{CustomerID: uuid.New(), ChannelID: ch, Email: ""}); err != nil || n != 0 {
		t.Errorf("an erasure with no address deleted %d reviews (%v)", n, err)
	}

	RegisterSubscribers(f.bus)
	before := len(f.heard(EventChanged))
	f.bus.Publish(ctx, &customer.CustomerErased{CustomerID: erased, ChannelID: ch, Email: guestEmail})
	f.bus.Publish(ctx, &customer.CustomerDeleted{CustomerID: uuid.New(), ChannelID: ch})
	changes := f.heard(EventChanged)[before:]
	if len(changes) != 2 {
		t.Fatalf("%d changes announced for an erased and a deleted customer, want 2", len(changes))
	}
	for _, e := range changes {
		if c := e.(*Changed); c.ChannelID != ch || c.ReviewID != nil {
			t.Errorf("announced %+v, want a change on the customer's channel naming no review", c)
		}
	}
}
