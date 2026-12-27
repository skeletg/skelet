package companyreview

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func (f *fixture) reviews(channelID uuid.UUID) int {
	return f.count(`SELECT COUNT(*) FROM company_reviews WHERE channel_id = $1`, channelID)
}

// What moderation does in a later task, written straight in: the review published, with the company's answer
func (f *fixture) publishWithReply(id uuid.UUID) {
	f.exec(`UPDATE company_reviews SET status = 'approved', moderated_at = now(), moderation_note = 'fine', reply = 'Thank you', replied_at = now() WHERE id = $1`, id)
}

func (f *fixture) submit(channelID uuid.UUID, author Author, in SubmitInput) Review {
	f.t.Helper()
	rev, err := f.svc.Submit(context.Background(), channelID, author, in)
	if err != nil {
		f.t.Fatalf("submit: %v", err)
	}
	return rev
}

func (f *fixture) form(channelID uuid.UUID, author Author, orderID *uuid.UUID) Form {
	f.t.Helper()
	form, err := f.svc.Form(context.Background(), channelID, author, orderID)
	if err != nil {
		f.t.Fatalf("form: %v", err)
	}
	return form
}

// The form and the write agree on who is refused and why
func (f *fixture) refused(what string, want error, channelID uuid.UUID, author Author, orderID *uuid.UUID) {
	f.t.Helper()
	if _, err := f.svc.Submit(context.Background(), channelID, author, SubmitInput{OrderID: orderID, Rating: 5}); !errors.Is(err, want) {
		f.t.Errorf("%s: submit err = %v, want %v", what, err, want)
	}
	if form := f.form(channelID, author, orderID); form.CanWrite() || !errors.Is(form.Refusal, want) {
		f.t.Errorf("%s: the form's refusal = %v, want %v", what, form.Refusal, want)
	}
}

// 1.3, 1.4: an order is reviewed once it is fulfilled, and in no other state
func TestAnOrderIsReviewedOnceItIsFulfilled(t *testing.T) {
	f := newFixture(t)
	ch := f.channel()
	f.collect(ch, SubjectOrder)
	buyer := f.customerNamed(ch, "Mila", "Jovanović")

	for _, status := range []string{"draft", "pending", "confirmed", "processing", "partially_fulfilled", "on_hold", "cancelled"} {
		order := f.order(ch, buyer, status)
		f.refused("an order that is "+status, ErrOrderNotEligible, ch, customerAuthor(buyer), &order)
	}
	if n := f.reviews(ch); n != 0 {
		t.Fatalf("%d reviews stored from refused submissions", n)
	}

	order := f.order(ch, buyer, "fulfilled")
	rev := f.submit(ch, customerAuthor(buyer), SubmitInput{OrderID: &order, Rating: 4, Comment: " Arrived early ", Locale: "en"})
	if rev.Status != StatusPending || rev.Subject != SubjectOrder || rev.ChannelID != ch || rev.Revision != 1 {
		t.Errorf("stored as %+v, want a pending order review on the channel, revision 1", rev)
	}
	if rev.OrderID == nil || *rev.OrderID != order || rev.OrderNumber == "" || rev.CustomerID == nil || *rev.CustomerID != buyer {
		t.Errorf("order %v (%q), customer %v - want the order with its number, and its customer", rev.OrderID, rev.OrderNumber, rev.CustomerID)
	}
	if rev.Rating != 4 || rev.Comment != "Arrived early" || !rev.VerifiedBuyer || rev.AuthorName != "Mila J." {
		t.Errorf("content = %d %q, verified %v, by %q", rev.Rating, rev.Comment, rev.VerifiedBuyer, rev.AuthorName)
	}
	if n := f.reviews(ch); n != 1 {
		t.Errorf("%d reviews stored, want 1", n)
	}
}

// 1.4: only the order's buyer reviews it, and every other caller gets the one answer - a missing order included
func TestAnOrderIsReviewedOnlyByItsBuyer(t *testing.T) {
	f := newFixture(t)
	ch, elsewhere := f.channel(), f.channel()
	f.collect(ch, SubjectOrder)
	f.collect(elsewhere, SubjectOrder)
	buyer, stranger, foreigner := f.customer(ch), f.customer(ch), f.customer(elsewhere)
	order := f.order(ch, buyer, "fulfilled")
	foreign := f.order(elsewhere, foreigner, "fulfilled")
	guestOrder := f.guestOrder(ch, "greta@example.invalid", "fulfilled")
	missing := uuid.New()

	f.refused("another customer's order", ErrOrderNotEligible, ch, customerAuthor(stranger), &order)
	f.refused("an order placed on another channel", ErrOrderNotEligible, ch, customerAuthor(foreigner), &foreign)
	f.refused("this channel's order asked about on another", ErrOrderNotEligible, elsewhere, customerAuthor(buyer), &order)
	f.refused("an order that doesn't exist", ErrOrderNotEligible, ch, customerAuthor(buyer), &missing)
	f.refused("no order named", ErrOrderNotEligible, ch, customerAuthor(buyer), nil)
	f.refused("a visitor who is nobody", ErrOrderNotEligible, ch, Author{}, &order)
	f.refused("a guest with another address", ErrOrderNotEligible, ch, guestAuthor("someone@example.invalid"), &guestOrder)
	f.refused("a guest with no address", ErrOrderNotEligible, ch, guestAuthor("  "), &guestOrder)
	f.refused("an account's order claimed by its address", ErrOrderNotEligible, ch, guestAuthor("account@example.invalid"), &order)
	f.refused("a guest's order claimed by a customer", ErrOrderNotEligible, ch, customerAuthor(buyer), &guestOrder)
	if n := f.reviews(ch) + f.reviews(elsewhere); n != 0 {
		t.Errorf("%d reviews stored from refused submissions", n)
	}
}

// 1.3, 3.10: a guest reviews their order by its id and address, however they type the address
func TestAGuestReviewsTheirOrderByItsAddress(t *testing.T) {
	f := newFixture(t)
	ch := f.channel()
	f.collect(ch, SubjectOrder)
	order := f.guestOrder(ch, "Greta.Guest@Example.invalid", "fulfilled")

	rev := f.submit(ch, guestAuthor(" greta.guest@example.INVALID "), SubmitInput{OrderID: &order, Rating: 5})
	if rev.CustomerID != nil || rev.OrderID == nil || *rev.OrderID != order || rev.AuthorName != "Greta G." || !rev.VerifiedBuyer {
		t.Errorf("stored as %+v, want a guest's review of the order by Greta G.", rev)
	}
	var stored string
	if err := f.conn.QueryRow(`SELECT author_email FROM company_reviews WHERE id = $1`, rev.ID).Scan(&stored); err != nil || stored != "greta.guest@example.invalid" {
		t.Errorf("address stored as %q (%v), want it lowercase", stored, err)
	}
	if form := f.form(ch, guestAuthor("GRETA.GUEST@example.invalid"), &order); form.Existing == nil || form.Existing.ID != rev.ID || !form.Editable {
		t.Errorf("the guest's form = %+v, want their review to change", form)
	}
}

// 1.5: each order has its own review, and changing one leaves the others as they are
func TestEachOrderHasItsOwnReview(t *testing.T) {
	f := newFixture(t)
	ch := f.channel()
	f.collect(ch, SubjectOrder)
	buyer := f.customer(ch)
	first, second := f.order(ch, buyer, "fulfilled"), f.order(ch, buyer, "fulfilled")

	one := f.submit(ch, customerAuthor(buyer), SubmitInput{OrderID: &first, Rating: 5, Comment: "First"})
	two := f.submit(ch, customerAuthor(buyer), SubmitInput{OrderID: &second, Rating: 2, Comment: "Second"})
	if one.ID == two.ID || f.reviews(ch) != 2 {
		t.Fatalf("two orders gave %d reviews", f.reviews(ch))
	}
	// A customer with no name on their account is named from the order
	if one.AuthorName != "Billing N." {
		t.Errorf("author = %q, want the order's name", one.AuthorName)
	}
	f.publishWithReply(two.ID)
	changed := f.submit(ch, customerAuthor(buyer), SubmitInput{OrderID: &first, Rating: 1, Comment: "First, corrected"})
	if changed.ID != one.ID || changed.Revision != 2 {
		t.Errorf("the first order's review after its edit = %+v", changed)
	}
	if other := f.form(ch, customerAuthor(buyer), &second).Existing; other == nil || other.Status != StatusApproved || other.Revision != 1 || other.Comment != "Second" || other.Reply == nil {
		t.Errorf("the second order's review after the first's edit = %+v, want it untouched", other)
	}
}

// 2.2, 2.3, 2.6, 2.8: one review of the company per customer, a purchase needed while the channel says so
func TestACustomerReviewsTheCompanyOnce(t *testing.T) {
	f := newFixture(t)
	ch := f.channel()
	f.collect(ch, SubjectCompany)
	buyer := f.customerNamed(ch, "Mila", "")
	author := customerAuthor(buyer)

	f.refused("a customer who never ordered", ErrPurchaseRequired, ch, author, nil)
	f.order(ch, buyer, "processing")
	f.order(ch, buyer, "cancelled")
	f.refused("a customer whose orders aren't fulfilled", ErrPurchaseRequired, ch, author, nil)

	f.set(ch, PathRequirePurchase, "false")
	rev := f.submit(ch, author, SubmitInput{Rating: 3, Comment: "Looks fine"})
	if rev.Subject != SubjectCompany || rev.OrderID != nil || rev.OrderNumber != "" || rev.VerifiedBuyer || rev.AuthorName != "Mila" {
		t.Errorf("stored as %+v, want an unverified review of the company with no order", rev)
	}

	// Writing again replaces it, and whether they are a buyer is looked at again
	f.order(ch, buyer, "fulfilled")
	again := f.submit(ch, author, SubmitInput{Rating: 5, Comment: "It arrived, and it is good"})
	if again.ID != rev.ID || again.Revision != 2 || !again.VerifiedBuyer || again.Rating != 5 {
		t.Errorf("after writing again = %+v, want the same review, verified, revision 2", again)
	}
	f.set(ch, PathRequirePurchase, "true")
	if form := f.form(ch, author, nil); !form.CanWrite() || form.Existing == nil || form.Existing.ID != rev.ID || !form.Editable {
		t.Errorf("a buyer's form while a purchase is required = %+v, want their review to change", form)
	}
	if n := f.reviews(ch); n != 1 {
		t.Errorf("%d reviews stored, want 1", n)
	}
}

// 2.4, 2.5: without an account a review takes an order to prove, whatever the purchase setting says
func TestOnlyACustomerOrAProvenOrderWritesACompanyReview(t *testing.T) {
	f := newFixture(t)
	ch, elsewhere := f.channel(), f.channel()
	f.collect(ch, SubjectCompany)
	f.set(ch, PathRequirePurchase, "false")
	fulfilled := f.guestOrder(ch, "greta@example.invalid", "fulfilled")
	pending := f.guestOrder(ch, "greta@example.invalid", "pending")
	foreign := f.guestOrder(elsewhere, "greta@example.invalid", "fulfilled")
	visitor := f.customer(elsewhere)

	f.refused("a visitor who is nobody", ErrSignInRequired, ch, Author{}, nil)
	f.refused("a visitor naming an order with no address", ErrSignInRequired, ch, Author{}, &fulfilled)
	f.refused("an address with no order", ErrSignInRequired, ch, guestAuthor("greta@example.invalid"), nil)
	f.refused("another channel's customer", ErrSignInRequired, ch, customerAuthor(visitor), nil)
	f.refused("a guest with another address", ErrOrderNotEligible, ch, guestAuthor("someone@example.invalid"), &fulfilled)
	f.refused("a guest whose order isn't fulfilled", ErrOrderNotEligible, ch, guestAuthor("greta@example.invalid"), &pending)
	f.refused("a guest proving another channel's order", ErrOrderNotEligible, ch, guestAuthor("greta@example.invalid"), &foreign)
	if n := f.reviews(ch); n != 0 {
		t.Fatalf("%d reviews stored from refused submissions", n)
	}

	rev := f.submit(ch, guestAuthor("greta@example.invalid"), SubmitInput{OrderID: &fulfilled, Rating: 4})
	if rev.Subject != SubjectCompany || rev.CustomerID != nil || rev.OrderID == nil || *rev.OrderID != fulfilled || !rev.VerifiedBuyer || rev.AuthorName != "Greta G." {
		t.Errorf("stored as %+v, want a guest's verified review of the company", rev)
	}
}

// 2.6: a guest is one author across the orders placed with their address, per channel
func TestAGuestIsOneAuthorAcrossTheirOrders(t *testing.T) {
	f := newFixture(t)
	ch, elsewhere := f.channel(), f.channel()
	f.collect(ch, SubjectCompany)
	f.collect(elsewhere, SubjectCompany)
	first := f.guestOrder(ch, "greta@example.invalid", "fulfilled")
	second := f.guestOrder(ch, "Greta@Example.invalid", "fulfilled")
	foreign := f.guestOrder(elsewhere, "greta@example.invalid", "fulfilled")
	other := f.guestOrder(ch, "gustav@example.invalid", "fulfilled")

	one := f.submit(ch, guestAuthor("greta@example.invalid"), SubmitInput{OrderID: &first, Rating: 5, Comment: "Once"})
	two := f.submit(ch, guestAuthor("GRETA@example.invalid"), SubmitInput{OrderID: &second, Rating: 4, Comment: "Twice"})
	if two.ID != one.ID || two.Revision != 2 || two.Comment != "Twice" || two.OrderID == nil || *two.OrderID != second {
		t.Errorf("the second order's submission = %+v, want the first review replaced and now proved by the second order", two)
	}
	if form := f.form(ch, guestAuthor("greta@example.invalid"), &first); form.Existing == nil || form.Existing.ID != one.ID || !form.Editable {
		t.Errorf("the form reached through the first order = %+v, want the one review", form)
	}
	f.submit(ch, guestAuthor("gustav@example.invalid"), SubmitInput{OrderID: &other, Rating: 1})
	abroad := f.submit(elsewhere, guestAuthor("greta@example.invalid"), SubmitInput{OrderID: &foreign, Rating: 2})
	if abroad.ID == one.ID || f.reviews(ch) != 2 || f.reviews(elsewhere) != 1 {
		t.Errorf("reviews: %d here, %d elsewhere - want one per guest here and the other channel's own", f.reviews(ch), f.reviews(elsewhere))
	}
}

// A channel asking about delivery (required) and packaging, with a customer who may review it
func (f *fixture) companyWithAspects() (ch uuid.UUID, author Author, delivery, packaging Aspect) {
	f.t.Helper()
	ch = f.channel()
	f.collect(ch, SubjectCompany)
	saved, err := f.svc.SaveAspects(context.Background(), ch, []AspectInput{
		{Labels: map[string]string{"en": "Delivery"}, IsRequired: true},
		{Labels: map[string]string{"en": "Packaging"}},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	buyer := f.customer(ch)
	f.order(ch, buyer, "fulfilled")
	return ch, customerAuthor(buyer), saved[0], saved[1]
}

// 4.1, 4.2: the form comes back filled, and sending it back as it is changes nothing
func TestAnUnchangedEditLeavesTheReviewAsItIs(t *testing.T) {
	f := newFixture(t)
	ch, author, delivery, packaging := f.companyWithAspects()
	said := SubmitInput{Rating: 4, Comment: "Quick and careful", AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 3}}
	rev := f.submit(ch, author, said)
	f.publishWithReply(rev.ID)

	form := f.form(ch, author, nil)
	if !form.CanWrite() || len(form.Aspects) != 2 || form.Aspects[0].ID != delivery.ID {
		t.Fatalf("the form asks %+v, want delivery then packaging", form.Aspects)
	}
	if e := form.Existing; e == nil || !form.Editable || e.Rating != 4 || e.Comment != "Quick and careful" || e.AspectRatings[delivery.ID] != 5 || e.AspectRatings[packaging.ID] != 3 || e.Status != StatusApproved {
		t.Fatalf("the form's review = %+v, want what was written and where it stands", form.Existing)
	}

	said.Comment = "  Quick and careful\n"
	same := f.submit(ch, author, said)
	if same.Status != StatusApproved || same.Reply == nil || *same.Reply != "Thank you" || same.Revision != 1 || !same.UpdatedAt.Equal(form.Existing.UpdatedAt) {
		t.Errorf("after an edit that changes nothing = %+v, want it published with its answer, untouched", same)
	}
	if events := f.events(); len(events) != 1 {
		t.Errorf("%d submitted events, want the first writing's alone", len(events))
	}
}

// 4.2: a changed review is moderated again, and the answer to what it used to say goes
func TestAChangedEditGoesBackToModeration(t *testing.T) {
	f := newFixture(t)
	ch, author, delivery, packaging := f.companyWithAspects()
	rev := f.submit(ch, author, SubmitInput{Rating: 4, Comment: "Quick", AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 3}})

	for i, edit := range []SubmitInput{
		{Rating: 2, Comment: "Quick", AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 3}},
		{Rating: 2, Comment: "Quick, but broken", AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 3}},
		{Rating: 2, Comment: "Quick, but broken", AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 1}},
		{Rating: 2, Comment: "Quick, but broken", AspectRatings: map[uuid.UUID]int{delivery.ID: 5}},
	} {
		f.publishWithReply(rev.ID)
		got := f.submit(ch, author, edit)
		if got.ID != rev.ID || got.Status != StatusPending || got.Revision != i+2 {
			t.Fatalf("edit %d: %+v, want the same review pending at revision %d", i+1, got, i+2)
		}
		if got.Reply != nil || got.RepliedAt != nil || got.ModeratedAt != nil || got.ModerationNote != "" {
			t.Errorf("edit %d: reply %v, moderated %v %q - want the earlier decision and answer gone", i+1, got.Reply, got.ModeratedAt, got.ModerationNote)
		}
		if !got.SubmittedAt.Equal(rev.SubmittedAt) || got.Rating != edit.Rating || got.Comment != edit.Comment || len(got.AspectRatings) != len(edit.AspectRatings) {
			t.Errorf("edit %d: stored %+v, want what was sent and the day it was first written", i+1, got)
		}
	}
	if n := f.count(`SELECT COUNT(*) FROM company_review_aspect_ratings WHERE review_id = $1`, rev.ID); n != 1 {
		t.Errorf("%d aspect ratings stored, want the one the last edit kept", n)
	}

	events := f.events()
	if len(events) != 5 {
		t.Fatalf("%d submitted events, want one per writing", len(events))
	}
	for i, e := range events {
		if e.ReviewID != rev.ID || e.Revision != i+1 || e.Status != StatusPending || e.ChannelID != ch || e.Subject != SubjectCompany {
			t.Errorf("event %d = %+v, want revision %d of the pending review", i, e, i+1)
		}
		if e.OrderID != nil || e.OrderNumber != nil {
			t.Errorf("event %d names order %v %v for a review that has none", i, e.OrderID, e.OrderNumber)
		}
	}
}

// 4.3: what was said about an aspect stays when the aspect is retired, and the form stops asking
func TestARetiredAspectsRatingIsKept(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, author, delivery, packaging := f.companyWithAspects()
	rev := f.submit(ch, author, SubmitInput{Rating: 4, AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 3}})

	all, _ := f.svc.Aspects(ctx, ch)
	set := asInput(all)
	set[0].Retired = true
	if _, err := f.svc.SaveAspects(ctx, ch, set); err != nil {
		t.Fatal(err)
	}
	form := f.form(ch, author, nil)
	if len(form.Aspects) != 1 || form.Aspects[0].ID != packaging.ID {
		t.Fatalf("the form asks %+v, want packaging alone", form.Aspects)
	}
	if form.Existing.AspectRatings[delivery.ID] != 5 {
		t.Errorf("the review's ratings = %v, want delivery's kept", form.Existing.AspectRatings)
	}

	// Delivery was required; retired, it is neither asked for nor taken
	if _, err := f.svc.Submit(ctx, ch, author, SubmitInput{Rating: 4, AspectRatings: map[uuid.UUID]int{delivery.ID: 1, packaging.ID: 3}}); !errors.Is(err, ErrUnknownAspect) {
		t.Errorf("rating a retired aspect: err = %v, want ErrUnknownAspect", err)
	}
	same := f.submit(ch, author, SubmitInput{Rating: 4, AspectRatings: map[uuid.UUID]int{packaging.ID: 3}})
	if same.Revision != 1 {
		t.Errorf("sending back what the form shows made revision %d, want nothing changed", same.Revision)
	}
	edited := f.submit(ch, author, SubmitInput{Rating: 4, AspectRatings: map[uuid.UUID]int{packaging.ID: 1}})
	if edited.ID != rev.ID || edited.Revision != 2 || edited.AspectRatings[delivery.ID] != 5 || edited.AspectRatings[packaging.ID] != 1 {
		t.Errorf("after an edit = %+v, want packaging changed and delivery's rating kept", edited)
	}
	cleared := f.submit(ch, author, SubmitInput{Rating: 4})
	if len(cleared.AspectRatings) != 1 || cleared.AspectRatings[delivery.ID] != 5 {
		t.Errorf("after leaving packaging unrated = %v, want the retired aspect's rating alone", cleared.AspectRatings)
	}
}

// 8.2, 8.3, 8.4: nothing is collected until a channel turns it on, and turning it off keeps what was collected
func TestAChannelWithCompanyReviewsOffTakesNone(t *testing.T) {
	f := newFixture(t)
	ch := f.channel()
	buyer := f.customer(ch)
	order := f.order(ch, buyer, "fulfilled")
	author := customerAuthor(buyer)

	f.refused("a channel that never turned them on", ErrDisabled, ch, author, &order)
	if form := f.form(ch, author, &order); form.Subject != SubjectOrder || len(form.Aspects) != 0 || form.Existing != nil {
		t.Errorf("the form while off = %+v, want nothing but the default subject", form)
	}

	f.collect(ch, SubjectOrder)
	rev := f.submit(ch, author, SubmitInput{OrderID: &order, Rating: 5})
	f.set(ch, PathEnabled, "false")
	f.refused("a channel that turned them off", ErrDisabled, ch, author, &order)
	if n := f.reviews(ch); n != 1 {
		t.Fatalf("%d reviews after turning off, want the one collected kept", n)
	}
	f.set(ch, PathEnabled, "true")
	if form := f.form(ch, author, &order); form.Existing == nil || form.Existing.ID != rev.ID {
		t.Errorf("the form once back on = %+v, want the review as it was", form)
	}

	// A service given no settings reads every channel as off
	bare := NewService(f.svc.repo, f.svc.tx, f, f.svc.buyers)
	if _, err := bare.Submit(context.Background(), ch, author, SubmitInput{OrderID: &order, Rating: 5}); !errors.Is(err, ErrDisabled) {
		t.Errorf("a service with no settings: err = %v, want ErrDisabled", err)
	}
}

// 8.5, 8.6: changing the subject leaves what was written as it is, and its author writes anew under the new one
func TestAChangedSubjectLeavesEarlierReviewsAlone(t *testing.T) {
	f := newFixture(t)
	ch := f.channel()
	f.collect(ch, SubjectCompany)
	buyer := f.customer(ch)
	order := f.order(ch, buyer, "fulfilled")
	author := customerAuthor(buyer)
	guestOrder := f.guestOrder(ch, "greta@example.invalid", "fulfilled")
	guest := guestAuthor("greta@example.invalid")

	ofCompany := f.submit(ch, author, SubmitInput{Rating: 5, Comment: "About the company"})
	guestOfCompany := f.submit(ch, guest, SubmitInput{OrderID: &guestOrder, Rating: 4})
	f.publishWithReply(ofCompany.ID)

	// Orders become the subject: the earlier review is shown, not changed, and the order's form starts empty
	f.set(ch, PathSubject, string(SubjectOrder))
	for who, form := range map[string]Form{"customer": f.form(ch, author, &order), "guest": f.form(ch, guest, &guestOrder)} {
		if !form.CanWrite() || form.Subject != SubjectOrder || form.Existing == nil || form.Editable {
			t.Fatalf("%s's form after the switch = %+v, want the earlier review shown as not theirs to change", who, form)
		}
	}
	ofOrder := f.submit(ch, author, SubmitInput{OrderID: &order, Rating: 1, Comment: "About the order"})
	guestOfOrder := f.submit(ch, guest, SubmitInput{OrderID: &guestOrder, Rating: 2})
	if ofOrder.ID == ofCompany.ID || guestOfOrder.ID == guestOfCompany.ID || ofOrder.Subject != SubjectOrder || f.reviews(ch) != 4 {
		t.Fatalf("writing under the new subject: %d reviews, want the two new ones beside the two earlier", f.reviews(ch))
	}
	if form := f.form(ch, author, &order); form.Existing == nil || form.Existing.ID != ofOrder.ID || !form.Editable {
		t.Errorf("the order's form once reviewed = %+v, want the order's review to change", form)
	}

	// Back to the company: each author's review of the company is theirs to change again, published as it was
	f.set(ch, PathSubject, string(SubjectCompany))
	back := f.form(ch, author, &order)
	if back.Existing == nil || back.Existing.ID != ofCompany.ID || !back.Editable {
		t.Fatalf("the form after switching back = %+v, want the review of the company", back)
	}
	if e := back.Existing; e.Status != StatusApproved || e.Revision != 1 || e.Comment != "About the company" || e.Reply == nil {
		t.Errorf("the earlier review = %+v, want it published and untouched by the order's review", e)
	}

	// An author with only an order's review sees it beside an empty form, when they come by that order
	later := f.customer(ch)
	laterOrder := f.order(ch, later, "fulfilled")
	f.set(ch, PathSubject, string(SubjectOrder))
	onlyOrder := f.submit(ch, customerAuthor(later), SubmitInput{OrderID: &laterOrder, Rating: 3})
	f.set(ch, PathSubject, string(SubjectCompany))
	if form := f.form(ch, customerAuthor(later), &laterOrder); form.Existing == nil || form.Existing.ID != onlyOrder.ID || form.Editable {
		t.Errorf("the form reached by a reviewed order = %+v, want that review shown, not to change", form)
	}
	if form := f.form(ch, customerAuthor(later), &order); form.Existing != nil {
		t.Errorf("naming someone else's order showed its review: %+v", form.Existing)
	}
	if form := f.form(ch, customerAuthor(later), nil); !form.CanWrite() || form.Existing != nil {
		t.Errorf("the form reached with no order = %+v, want it empty", form)
	}
}

// 3.9: a request that names no channel is refused before anything is read
func TestARequestWithNoChannelIsRefused(t *testing.T) {
	f := newFixture(t)
	author := customerAuthor(uuid.New())
	if _, err := f.svc.Submit(context.Background(), uuid.Nil, author, SubmitInput{Rating: 5}); !errors.Is(err, ErrChannelRequired) {
		t.Errorf("submit with no channel: err = %v, want ErrChannelRequired", err)
	}
	if _, err := f.svc.Form(context.Background(), uuid.Nil, author, nil); !errors.Is(err, ErrChannelRequired) {
		t.Errorf("form with no channel: err = %v, want ErrChannelRequired", err)
	}
}

// 1.6, 2.7: submissions arriving together leave one review, and none of them is lost or fails
func TestSubmissionsArrivingTogetherLeaveOneReview(t *testing.T) {
	const together = 8
	for name, setup := range map[string]func(f *fixture) (uuid.UUID, Author, *uuid.UUID){
		"an order": func(f *fixture) (uuid.UUID, Author, *uuid.UUID) {
			ch := f.channel()
			f.collect(ch, SubjectOrder)
			buyer := f.customer(ch)
			order := f.order(ch, buyer, "fulfilled")
			return ch, customerAuthor(buyer), &order
		},
		"the company, by a customer": func(f *fixture) (uuid.UUID, Author, *uuid.UUID) {
			ch := f.channel()
			f.collect(ch, SubjectCompany)
			buyer := f.customer(ch)
			f.order(ch, buyer, "fulfilled")
			return ch, customerAuthor(buyer), nil
		},
		"the company, by a guest": func(f *fixture) (uuid.UUID, Author, *uuid.UUID) {
			ch := f.channel()
			f.collect(ch, SubjectCompany)
			order := f.guestOrder(ch, "greta@example.invalid", "fulfilled")
			return ch, guestAuthor("greta@example.invalid"), &order
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			ch, author, order := setup(f)
			var wg sync.WaitGroup
			errs := make([]error, together)
			for i := range together {
				wg.Go(func() {
					_, errs[i] = f.svc.Submit(context.Background(), ch, author, SubmitInput{OrderID: order, Rating: 1 + i%5, Comment: fmt.Sprintf("Say %d", i)})
				})
			}
			wg.Wait()
			for i, err := range errs {
				if err != nil {
					t.Errorf("submission %d: %v", i, err)
				}
			}
			if n := f.reviews(ch); n != 1 {
				t.Fatalf("%d reviews, want 1", n)
			}
			// Each said something else, so each is one revision of the one review
			if rev := f.form(ch, author, order).Existing; rev == nil || rev.Revision != together {
				t.Errorf("the review = %+v, want revision %d", rev, together)
			}
			if events := f.events(); len(events) != together {
				t.Errorf("%d submitted events, want %d", len(events), together)
			}
		})
	}
}

// 3.6: a review is stored under the locale of the page it was written on, the channel's default or not
func TestAReviewKeepsTheLocaleOfItsPage(t *testing.T) {
	f := newFixture(t)
	ch := f.channel("en", "de")
	f.collect(ch, SubjectOrder)
	buyer := f.customer(ch)
	first, second := f.order(ch, buyer, "fulfilled"), f.order(ch, buyer, "fulfilled")
	author := customerAuthor(buyer)

	rev := f.submit(ch, author, SubmitInput{OrderID: &first, Rating: 5, Comment: "Sehr gut", Locale: "de-AT"})
	if rev.Locale != "de-at" {
		t.Errorf("written on a de-AT page, stored as %q", rev.Locale)
	}
	if again := f.submit(ch, author, SubmitInput{OrderID: &first, Rating: 5, Comment: "Very good", Locale: "EN"}); again.Locale != "en" {
		t.Errorf("rewritten on an English page, stored as %q", again.Locale)
	}
	if blank := f.submit(ch, author, SubmitInput{OrderID: &second, Rating: 5}); blank.Locale != "en" {
		t.Errorf("written with no locale named, stored as %q - want the channel's default", blank.Locale)
	}

	// An order's review is announced with its order
	events := f.events()
	if len(events) != 3 {
		t.Fatalf("%d submitted events, want 3", len(events))
	}
	var written *Submitted
	for i, e := range events {
		if e.Locale == "de-at" {
			written = &events[i]
		}
	}
	if e := written; e == nil || e.OrderID == nil || *e.OrderID != first || e.OrderNumber == nil || *e.OrderNumber != rev.OrderNumber || e.Subject != SubjectOrder || e.Revision != 1 || e.Rating != 5 {
		t.Errorf("the first writing's event = %+v, want the order, its number and the page's locale", e)
	}
}
