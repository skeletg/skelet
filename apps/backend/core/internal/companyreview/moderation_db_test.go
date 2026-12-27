package companyreview

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 6.5, 6.9: a decision records who made it - an admin or an integration's token - when, and why if they said
func TestADecisionRecordsWhoWhenAndWhy(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, author, delivery, _ := f.companyWithAspects()
	rev := f.submit(ch, author, SubmitInput{Rating: 4, AspectRatings: map[uuid.UUID]int{delivery.ID: 5}})
	admin, token := f.admin(), f.integration()

	approved, err := f.svc.Approve(ctx, rev.ID, admin, "  Checked the order ")
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != StatusApproved || approved.ModeratedBy == nil || *approved.ModeratedBy != admin.ID || approved.ModeratedByIntegration != nil {
		t.Errorf("approved by an admin = %+v, want it approved by that admin", approved)
	}
	if approved.ModeratedAt == nil || time.Since(*approved.ModeratedAt) > time.Minute || approved.ModerationNote != "Checked the order" {
		t.Errorf("decided at %v with note %q, want now and the note trimmed", approved.ModeratedAt, approved.ModerationNote)
	}
	// 6.4: opened, it shows what was said about each aspect
	if got, err := f.svc.Get(ctx, rev.ID); err != nil || got.AspectRatings[delivery.ID] != 5 || got.Status != StatusApproved {
		t.Errorf("the review as read back = %+v, %v", got, err)
	}

	rejected, err := f.svc.Reject(ctx, rev.ID, token, "")
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != StatusRejected || rejected.ModeratedBy != nil || rejected.ModeratedByIntegration == nil || *rejected.ModeratedByIntegration != token.ID || rejected.ModerationNote != "" {
		t.Errorf("rejected by a token = %+v, want it rejected by that integration with no note", rejected)
	}

	// Deciding the same again is recorded and announces nothing
	if again, err := f.svc.Reject(ctx, rev.ID, admin, "Still no"); err != nil || again.ModeratedBy == nil || again.ModerationNote != "Still no" {
		t.Errorf("rejected again = %+v, %v - want the newer who and why", again, err)
	}
	if approvals, rejections := f.heard(EventApproved), f.heard(EventRejected); len(approvals) != 1 || len(rejections) != 1 {
		t.Fatalf("%d approved and %d rejected events, want one of each", len(approvals), len(rejections))
	}
	e := f.heard(EventApproved)[0].(*Approved)
	if e.ReviewID != rev.ID || e.ChannelID != ch || e.Status != StatusApproved || e.Rating != 4 || e.Revision != 1 || e.Subject != SubjectCompany || e.OrderID != nil {
		t.Errorf("the approved event = %+v", e)
	}
	if e := f.heard(EventRejected)[0].(*Rejected); e.Status != StatusRejected || e.EventChannelID() != ch {
		t.Errorf("the rejected event = %+v", e)
	}

	for what, call := range map[string]func() error{
		"approve": func() error { _, err := f.svc.Approve(ctx, uuid.New(), admin, ""); return err },
		"reject":  func() error { _, err := f.svc.Reject(ctx, uuid.New(), admin, ""); return err },
		"reply":   func() error { _, err := f.svc.Reply(ctx, uuid.New(), admin, "Thanks"); return err },
		"unreply": func() error { _, err := f.svc.Reply(ctx, uuid.New(), admin, ""); return err },
		"get":     func() error { _, err := f.svc.Get(ctx, uuid.New()); return err },
	} {
		if err := call(); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s on a review that isn't there: err = %v, want ErrNotFound", what, err)
		}
	}
}

// 6.6: the company answers a published review, and only a published one
func TestOnlyAnApprovedReviewIsAnswered(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, author, delivery, _ := f.companyWithAspects()
	rev := f.submit(ch, author, SubmitInput{Rating: 2, Comment: "Late", AspectRatings: map[uuid.UUID]int{delivery.ID: 1}})
	admin, token := f.admin(), f.integration()

	if _, err := f.svc.Reply(ctx, rev.ID, admin, "Sorry"); !errors.Is(err, ErrNotApproved) {
		t.Errorf("answering a pending review: err = %v, want ErrNotApproved", err)
	}
	if _, err := f.svc.Reject(ctx, rev.ID, admin, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Reply(ctx, rev.ID, admin, "Sorry"); !errors.Is(err, ErrNotApproved) {
		t.Errorf("answering a rejected review: err = %v, want ErrNotApproved", err)
	}
	if got, _ := f.svc.Get(ctx, rev.ID); got.Reply != nil {
		t.Fatalf("a refused answer was stored: %q", *got.Reply)
	}

	if _, err := f.svc.Approve(ctx, rev.ID, admin, ""); err != nil {
		t.Fatal(err)
	}
	answered, err := f.svc.Reply(ctx, rev.ID, admin, "  We are sorry it was late ")
	if err != nil {
		t.Fatal(err)
	}
	if answered.Reply == nil || *answered.Reply != "We are sorry it was late" || answered.RepliedBy == nil || *answered.RepliedBy != admin.ID || answered.RepliedAt == nil {
		t.Errorf("answered = %+v, want the answer trimmed, by the admin, with its time", answered)
	}
	if answered.Status != StatusApproved || answered.ModeratedBy == nil {
		t.Errorf("answering changed the decision: %+v", answered)
	}
	if byToken, err := f.svc.Reply(ctx, rev.ID, token, "Refund sent"); err != nil || *byToken.Reply != "Refund sent" || byToken.RepliedBy != nil || byToken.RepliedByIntegration == nil || *byToken.RepliedByIntegration != token.ID {
		t.Errorf("answered by a token = %+v, %v", byToken, err)
	}
	// The storefront shows it under the review
	if list, _, err := f.svc.PublicList(ctx, ch, 10, 0); err != nil || len(list) != 1 || list[0].Reply == nil || *list[0].Reply != "Refund sent" || list[0].RepliedAt == nil {
		t.Errorf("the storefront's list = %+v, %v - want the review with its answer", list, err)
	}

	// A blank answer takes it back, once
	for range 2 {
		cleared, err := f.svc.Reply(ctx, rev.ID, admin, "   ")
		if err != nil || cleared.Reply != nil || cleared.RepliedBy != nil || cleared.RepliedByIntegration != nil || cleared.RepliedAt != nil {
			t.Errorf("after taking the answer back = %+v, %v", cleared, err)
		}
	}
	if changes := f.heard(EventChanged); len(changes) != 3 {
		t.Errorf("%d changed events, want one per answer and one for taking it back", len(changes))
	}

	// An answer left on a review that is then rejected can still be taken back, and nobody is told - it wasn't showing
	if _, err := f.svc.Reply(ctx, rev.ID, admin, "Thanks"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Reject(ctx, rev.ID, admin, ""); err != nil {
		t.Fatal(err)
	}
	if cleared, err := f.svc.Reply(ctx, rev.ID, admin, ""); err != nil || cleared.Reply != nil {
		t.Errorf("taking back the answer to a rejected review = %+v, %v", cleared, err)
	}
	if changes := f.heard(EventChanged); len(changes) != 4 {
		t.Errorf("%d changed events, want 4", len(changes))
	}
}

// 7.7, 7.8: an author's change takes a published review off the storefront, and says so
func TestEditingAPublishedReviewTakesItOffTheStorefront(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, author, delivery, _ := f.companyWithAspects()
	rated := map[uuid.UUID]int{delivery.ID: 5}
	rev := f.submit(ch, author, SubmitInput{Rating: 5, Comment: "Great", AspectRatings: rated})
	f.submit(ch, author, SubmitInput{Rating: 5, Comment: "Great!", AspectRatings: rated})
	if changes := f.heard(EventChanged); len(changes) != 0 {
		t.Fatalf("%d changed events for edits of a review nobody could see", len(changes))
	}
	if _, err := f.svc.Approve(ctx, rev.ID, f.admin(), ""); err != nil {
		t.Fatal(err)
	}
	if _, total, _ := f.svc.PublicList(ctx, ch, 10, 0); total != 1 {
		t.Fatalf("%d reviews on the storefront once approved, want 1", total)
	}

	f.submit(ch, author, SubmitInput{Rating: 1, Comment: "It broke", AspectRatings: rated})
	if list, total, err := f.svc.PublicList(ctx, ch, 10, 0); err != nil || total != 0 || len(list) != 0 {
		t.Errorf("%d reviews on the storefront after the edit, want none until it is approved again", total)
	}
	changes := f.heard(EventChanged)
	if len(changes) != 1 {
		t.Fatalf("%d changed events, want 1", len(changes))
	}
	if e := changes[0].(*Changed); e.ReviewID == nil || *e.ReviewID != rev.ID || e.ChannelID != ch || e.EventChannelID() != ch {
		t.Errorf("the changed event = %+v", e)
	}
}

// 6.1, 6.2, 6.3: the list filters and pages on the server, and the count tiles count what the filters list
func TestTheListFiltersAndPagesOnTheServer(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	here, elsewhere := f.channel("en", "de"), f.channel()
	statuses := []Status{StatusPending, StatusApproved, StatusRejected}
	locales := []string{"en", "de"}
	base := time.Now().Add(-48 * time.Hour).Truncate(time.Second)

	type row struct {
		id     uuid.UUID
		status Status
		rating int
		locale string
	}
	const onThisChannel = 25
	var rows []row // oldest first
	for i := range onThisChannel {
		r := row{status: statuses[i%3], rating: 1 + i%5, locale: locales[i%2]}
		r.id = f.stored(here, r.status, r.rating, r.locale, base.Add(time.Duration(i)*time.Minute))
		rows = append(rows, r)
	}
	for i := range 3 {
		f.stored(elsewhere, StatusPending, 5, "en", base.Add(time.Duration(i)*time.Minute))
	}

	// Every page of a filter's list, in the order served
	all := func(filter ListFilter, size int) ([]Review, int) {
		t.Helper()
		var out []Review
		total := -1
		for offset := 0; ; offset += size {
			items, n, err := f.svc.List(ctx, filter, size, offset)
			if err != nil {
				t.Fatal(err)
			}
			if total >= 0 && n != total {
				t.Fatalf("the total changed between pages: %d, then %d", total, n)
			}
			total = n
			if len(items) > size {
				t.Fatalf("a page of %d holds %d", size, len(items))
			}
			out = append(out, items...)
			if len(items) < size {
				return out, total
			}
		}
	}

	// 6.3: more than one page, and every review is reached once, newest first
	listed, total := all(ListFilter{ChannelIDs: []uuid.UUID{here}}, 10)
	if total != onThisChannel || len(listed) != onThisChannel {
		t.Fatalf("paging through the channel: %d of %d reviews, want all %d", len(listed), total, onThisChannel)
	}
	for i, rev := range listed {
		if want := rows[onThisChannel-1-i]; rev.ID != want.id || rev.ChannelID != here || rev.Rating != want.rating || rev.Status != want.status || rev.Locale != want.locale {
			t.Fatalf("position %d holds %+v, want %+v", i, rev, want)
		}
	}

	// 6.2: each combination of filters lists exactly the matching reviews, and its tile says how many
	for _, status := range append([]*Status{nil}, &statuses[0], &statuses[1], &statuses[2]) {
		for rating := 0; rating <= 5; rating++ {
			for _, locale := range []string{"", "en", "de"} {
				filter := ListFilter{ChannelIDs: []uuid.UUID{here}, Status: status, Locale: locale}
				if rating > 0 {
					filter.Rating = &rating
				}
				want := 0
				for _, r := range rows {
					if (status == nil || r.status == *status) && (rating == 0 || r.rating == rating) && (locale == "" || r.locale == locale) {
						want++
					}
				}
				name := fmt.Sprintf("status %v, rating %d, locale %q", status, rating, locale)
				if status != nil {
					name = fmt.Sprintf("status %s, rating %d, locale %q", *status, rating, locale)
				}
				items, total := all(filter, 7)
				if total != want || len(items) != want {
					t.Errorf("%s: listed %d, total %d, want %d", name, len(items), total, want)
				}
				counts, err := f.svc.Counts(ctx, filter)
				if err != nil {
					t.Fatal(err)
				}
				if counts.In(status) != want {
					t.Errorf("%s: the tile says %d, the list holds %d", name, counts.In(status), want)
				}
			}
		}
	}

	// The channels are the caller's: none sees nothing, both see both, and no narrowing sees everything
	if _, total, err := f.svc.List(ctx, ListFilter{ChannelIDs: []uuid.UUID{}}, 10, 0); err != nil || total != 0 {
		t.Errorf("an admin with no channel sees %d reviews (%v), want none", total, err)
	}
	if counts, err := f.svc.Counts(ctx, ListFilter{ChannelIDs: []uuid.UUID{}}); err != nil || counts.Total() != 0 {
		t.Errorf("an admin with no channel counts %d reviews (%v), want none", counts.Total(), err)
	}
	if _, total, _ := f.svc.List(ctx, ListFilter{ChannelIDs: []uuid.UUID{here, elsewhere}}, 10, 0); total != onThisChannel+3 {
		t.Errorf("both channels hold %d reviews, want %d", total, onThisChannel+3)
	}
	if _, total, _ := f.svc.List(ctx, ListFilter{}, 10, 0); total < onThisChannel+3 {
		t.Errorf("every channel holds %d reviews, want at least %d", total, onThisChannel+3)
	}
	if counts, _ := f.svc.Counts(ctx, ListFilter{ChannelIDs: []uuid.UUID{here}}); counts.Pending != 9 || counts.Approved != 8 || counts.Rejected != 8 || counts.Total() != onThisChannel {
		t.Errorf("the channel's tiles = %+v, want 9 pending, 8 approved, 8 rejected", counts)
	}

	// A page is held to a size the server chooses, and a locale is matched whatever its case
	for _, tc := range []struct{ limit, offset, want int }{{0, 0, 20}, {-5, 0, 20}, {1000, 0, onThisChannel}, {10, -3, 10}, {10, 999, 0}} {
		if items, _, err := f.svc.List(ctx, ListFilter{ChannelIDs: []uuid.UUID{here}}, tc.limit, tc.offset); err != nil || len(items) != tc.want {
			t.Errorf("limit %d offset %d gave %d reviews (%v), want %d", tc.limit, tc.offset, len(items), err, tc.want)
		}
	}
	if _, total, _ := f.svc.List(ctx, ListFilter{ChannelIDs: []uuid.UUID{here}, Locale: " DE "}, 10, 0); total != 12 {
		t.Errorf("locale \" DE \" lists %d reviews, want the 12 written in German", total)
	}
}

// 6.1, 6.4: a listed review carries its order's number when it has an order, and what it says about each aspect
func TestAListedReviewCarriesItsOrderAndAspects(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, author, delivery, packaging := f.companyWithAspects()
	ofCompany := f.submit(ch, author, SubmitInput{Rating: 4, AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 2}})
	f.set(ch, PathSubject, string(SubjectOrder))
	buyer := f.customer(ch)
	order := f.order(ch, buyer, "fulfilled")
	ofOrder := f.submit(ch, customerAuthor(buyer), SubmitInput{OrderID: &order, Rating: 3, AspectRatings: map[uuid.UUID]int{delivery.ID: 1}})

	items, total, err := f.svc.List(ctx, ListFilter{ChannelIDs: []uuid.UUID{ch}}, 10, 0)
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("listed %d of %d (%v), want both", len(items), total, err)
	}
	byID := map[uuid.UUID]Review{items[0].ID: items[0], items[1].ID: items[1]}
	if got := byID[ofOrder.ID]; got.OrderID == nil || *got.OrderID != order || got.OrderNumber == "" || got.Subject != SubjectOrder || !got.VerifiedBuyer || len(got.AspectRatings) != 1 || got.AspectRatings[delivery.ID] != 1 {
		t.Errorf("the order's review as listed = %+v", got)
	}
	if got := byID[ofCompany.ID]; got.OrderID != nil || got.OrderNumber != "" || got.Subject != SubjectCompany || got.AspectRatings[delivery.ID] != 5 || got.AspectRatings[packaging.ID] != 2 {
		t.Errorf("the company's review as listed = %+v", got)
	}
}
