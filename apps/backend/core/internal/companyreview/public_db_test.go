package companyreview

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func (f *fixture) approve(ids ...uuid.UUID) {
	f.t.Helper()
	admin := f.admin()
	for _, id := range ids {
		if _, err := f.svc.Approve(context.Background(), id, admin, ""); err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *fixture) summary(channelID uuid.UUID) Summary {
	f.t.Helper()
	sum, err := f.svc.Summary(context.Background(), channelID)
	if err != nil {
		f.t.Fatal(err)
	}
	return sum
}

func (f *fixture) public(channelID uuid.UUID, limit, offset int) ([]Review, int) {
	f.t.Helper()
	items, total, err := f.svc.PublicList(context.Background(), channelID, limit, offset)
	if err != nil {
		f.t.Fatal(err)
	}
	return items, total
}

func near(got *float64, want float64) bool { return got != nil && math.Abs(*got-want) < 1e-9 }

// 7.1 - 7.5, 7.7, 3.10: a storefront shows its own channel's approved reviews, in every language and of either
// subject, and its numbers are those reviews' numbers
func TestTheStorefrontShowsItsChannelsApprovedReviews(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, elsewhere := f.channel("en", "de"), f.channel()
	f.collect(ch, SubjectCompany)
	f.collect(elsewhere, SubjectCompany)
	f.set(ch, PathRequirePurchase, "false")
	aspects, err := f.svc.SaveAspects(ctx, ch, []AspectInput{
		{Labels: map[string]string{"en": "Delivery", "de": "Lieferung"}},
		{Labels: map[string]string{"en": "Packaging"}},
		{Labels: map[string]string{"en": "Support"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	delivery, packaging, support := aspects[0], aspects[1], aspects[2]

	// A buyer in English, a visitor in German who never ordered, a guest, and - from when orders were the subject - an order
	mila := f.customerNamed(ch, "Mila", "Jovanović")
	f.order(ch, mila, "fulfilled")
	five := f.submit(ch, customerAuthor(mila), SubmitInput{Rating: 5, Comment: "Great", Locale: "en", AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 4}})
	hans := f.customerNamed(ch, "Hans", "")
	four := f.submit(ch, customerAuthor(hans), SubmitInput{Rating: 4, Comment: "Gut", Locale: "de", AspectRatings: map[uuid.UUID]int{delivery.ID: 3}})
	guestOrder := f.guestOrder(ch, "greta.guest@example.invalid", "fulfilled")
	one := f.submit(ch, guestAuthor("greta.guest@example.invalid"), SubmitInput{OrderID: &guestOrder, Rating: 1, Comment: "Never again"})
	f.set(ch, PathSubject, string(SubjectOrder))
	order := f.order(ch, mila, "fulfilled")
	two := f.submit(ch, customerAuthor(mila), SubmitInput{OrderID: &order, Rating: 2, Comment: "This one was late", AspectRatings: map[uuid.UUID]int{delivery.ID: 1}})
	f.set(ch, PathSubject, string(SubjectCompany))
	// Not shown: one waiting, one turned down, and another channel's
	waiting := f.submit(ch, customerAuthor(f.customer(ch)), SubmitInput{Rating: 1, Comment: "Pending", AspectRatings: map[uuid.UUID]int{delivery.ID: 1}})
	turnedDown := f.submit(ch, customerAuthor(f.customer(ch)), SubmitInput{Rating: 1, Comment: "Rejected", AspectRatings: map[uuid.UUID]int{packaging.ID: 1}})
	if _, err := f.svc.Reject(ctx, turnedDown.ID, f.admin(), "spam"); err != nil {
		t.Fatal(err)
	}
	foreigner := f.customer(elsewhere)
	f.order(elsewhere, foreigner, "fulfilled")
	abroad := f.submit(elsewhere, customerAuthor(foreigner), SubmitInput{Rating: 3})
	f.approve(five.ID, four.ID, one.ID, two.ID, abroad.ID)

	sum := f.summary(ch)
	if !sum.Enabled || sum.Subject != SubjectCompany || sum.Count != 4 || !near(sum.Average, 3) || sum.Distribution != [5]int{1, 1, 0, 1, 1} {
		t.Errorf("the summary = %+v (average %v), want 4 reviews averaging 3, one each at 1, 2, 4 and 5 stars", sum, sum.Average)
	}
	if len(sum.Aspects) != 3 || sum.Aspects[0].Aspect.ID != delivery.ID || sum.Aspects[1].Aspect.ID != packaging.ID || sum.Aspects[2].Aspect.ID != support.ID {
		t.Fatalf("the summary's aspects = %+v, want the three in form order", sum.Aspects)
	}
	if d, p, s := sum.Aspects[0], sum.Aspects[1], sum.Aspects[2]; !near(d.Average, 3) || d.Count != 3 || !near(p.Average, 4) || p.Count != 1 || s.Average != nil || s.Count != 0 {
		t.Errorf("aspect averages: delivery %v of %d, packaging %v of %d, support %v of %d - want 3 of 3, 4 of 1, none", d.Average, d.Count, p.Average, p.Count, s.Average, s.Count)
	}
	if got := sum.Aspects[0].Aspect.Label("de-at", "en"); got != "Lieferung" {
		t.Errorf("delivery on a de-AT page is labelled %q", got)
	}

	// The list is the same reviews, newest first: the numbers above are these reviews' numbers
	list, total := f.public(ch, 10, 0)
	if total != sum.Count || len(list) != 4 {
		t.Fatalf("the list holds %d of %d, the summary counts %d", len(list), total, sum.Count)
	}
	wantOrder := []uuid.UUID{two.ID, one.ID, four.ID, five.ID}
	stars, starSum := [5]int{}, 0
	for i, rev := range list {
		if rev.ID != wantOrder[i] || rev.Status != StatusApproved || rev.ChannelID != ch {
			t.Errorf("position %d holds %s (%s on %s), want %s approved on this channel", i, rev.ID, rev.Status, rev.ChannelID, wantOrder[i])
		}
		stars[rev.Rating-1]++
		starSum += rev.Rating
	}
	if stars != sum.Distribution || !near(sum.Average, float64(starSum)/float64(len(list))) {
		t.Errorf("the list's stars %v averaging %v differ from the summary's %v, %v", stars, float64(starSum)/float64(len(list)), sum.Distribution, *sum.Average)
	}
	byID := map[uuid.UUID]Review{}
	for _, rev := range list {
		byID[rev.ID] = rev
	}
	if a, b := byID[five.ID], byID[four.ID]; a.Locale != "en" || b.Locale != "de" || a.Comment != "Great" || b.Comment != "Gut" {
		t.Errorf("languages and comments: %q %q, %q %q - want each as written", a.Locale, a.Comment, b.Locale, b.Comment)
	}
	// 7.4, 7.5: the verified mark, and the author by first name and initial
	if a, b, c := byID[five.ID], byID[four.ID], byID[one.ID]; !a.VerifiedBuyer || b.VerifiedBuyer || !c.VerifiedBuyer || a.AuthorName != "Mila J." || b.AuthorName != "Hans" || c.AuthorName != "Greta G." {
		t.Errorf("authors: %q verified %v, %q verified %v, %q verified %v", a.AuthorName, a.VerifiedBuyer, b.AuthorName, b.VerifiedBuyer, c.AuthorName, c.VerifiedBuyer)
	}
	if got := byID[five.ID].AspectRatings; len(got) != 2 || got[delivery.ID] != 5 || got[packaging.ID] != 4 {
		t.Errorf("the review's aspect ratings = %v", got)
	}
	if byID[two.ID].Subject != SubjectOrder {
		t.Errorf("the order's review is listed as %q", byID[two.ID].Subject)
	}

	// A page at a time
	first, _ := f.public(ch, 3, 0)
	rest, total := f.public(ch, 3, 3)
	if len(first) != 3 || len(rest) != 1 || total != 4 || rest[0].ID != five.ID {
		t.Errorf("pages of 3: %d then %d of %d", len(first), len(rest), total)
	}
	if defaulted, _ := f.public(ch, 0, -1); len(defaulted) != 4 {
		t.Errorf("a page with no size named holds %d", len(defaulted))
	}

	// The other channel sees its own and nothing of this one
	if other, total := f.public(elsewhere, 10, 0); total != 1 || len(other) != 1 || other[0].ID != abroad.ID {
		t.Errorf("the other channel lists %+v", other)
	}
	if other := f.summary(elsewhere); other.Count != 1 || !near(other.Average, 3) || len(other.Aspects) != 0 {
		t.Errorf("the other channel's summary = %+v", other)
	}

	// 3.10: nothing a storefront or an admin is handed carries the guest's address
	admins, _, err := f.svc.List(ctx, ListFilter{ChannelIDs: []uuid.UUID{ch}}, 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	form := f.form(ch, guestAuthor("greta.guest@example.invalid"), &guestOrder)
	for what, v := range map[string]any{"the public list": list, "the summary": sum, "the admin list": admins, "the guest's own form": form.Existing, "the events": f.heard(EventSubmitted)} {
		out, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.ToLower(string(out)), "greta.guest") || strings.Contains(string(out), "@") {
			t.Errorf("%s carries an email address: %s", what, out)
		}
	}
	_ = waiting
}

// 5.4: a retired aspect leaves the storefront's averages and each review's ratings, and keeps what was said
func TestARetiredAspectLeavesTheStorefront(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, author, delivery, packaging := f.companyWithAspects()
	rev := f.submit(ch, author, SubmitInput{Rating: 4, AspectRatings: map[uuid.UUID]int{delivery.ID: 5, packaging.ID: 2}})
	f.approve(rev.ID)

	all, _ := f.svc.Aspects(ctx, ch)
	set := asInput(all)
	set[0].Retired = true
	if _, err := f.svc.SaveAspects(ctx, ch, set); err != nil {
		t.Fatal(err)
	}
	if sum := f.summary(ch); len(sum.Aspects) != 1 || sum.Aspects[0].Aspect.ID != packaging.ID || !near(sum.Aspects[0].Average, 2) || sum.Count != 1 {
		t.Errorf("the summary after retiring delivery = %+v, want packaging alone", sum)
	}
	if list, _ := f.public(ch, 10, 0); len(list) != 1 || len(list[0].AspectRatings) != 1 || list[0].AspectRatings[packaging.ID] != 2 {
		t.Errorf("the listed review's aspect ratings = %v, want packaging alone", list[0].AspectRatings)
	}
	// An admin still sees it, and it comes back with the aspect
	if got, _ := f.svc.Get(ctx, rev.ID); got.AspectRatings[delivery.ID] != 5 {
		t.Errorf("the stored ratings = %v, want delivery's kept", got.AspectRatings)
	}
	set[0].Retired = false
	if _, err := f.svc.SaveAspects(ctx, ch, set); err != nil {
		t.Fatal(err)
	}
	if sum := f.summary(ch); len(sum.Aspects) != 2 || !near(sum.Aspects[0].Average, 5) {
		t.Errorf("the summary once delivery is asked again = %+v", sum.Aspects)
	}
}

// 7.10: with no approved review there is no rating - not a zero
func TestAChannelWithNoApprovedReviewHasNoRating(t *testing.T) {
	f := newFixture(t)
	ch, author, delivery, _ := f.companyWithAspects()

	for _, when := range []string{"before any review", "with one waiting"} {
		sum := f.summary(ch)
		if !sum.Enabled || sum.Count != 0 || sum.Average != nil || sum.Distribution != [5]int{} {
			t.Errorf("%s the summary = %+v (average %v), want no rating at all", when, sum, sum.Average)
		}
		if len(sum.Aspects) != 2 || sum.Aspects[0].Average != nil || sum.Aspects[0].Count != 0 {
			t.Errorf("%s the aspects = %+v, want both asked and neither rated", when, sum.Aspects)
		}
		if list, total := f.public(ch, 10, 0); total != 0 || len(list) != 0 || list == nil {
			t.Errorf("%s the list = %v of %d, want an empty list", when, list, total)
		}
		f.submit(ch, author, SubmitInput{Rating: 1, AspectRatings: map[uuid.UUID]int{delivery.ID: 1}})
	}
	// Writing is still offered where requirement 2 allows it
	if form := f.form(ch, author, nil); !form.CanWrite() {
		t.Errorf("the form is refused with %v", form.Refusal)
	}
}

// 8.2, 8.4, 3.9: off shows nothing and keeps everything, and no channel is refused
func TestAChannelWithCompanyReviewsOffShowsNone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ch, author, delivery, _ := f.companyWithAspects()
	rev := f.submit(ch, author, SubmitInput{Rating: 5, AspectRatings: map[uuid.UUID]int{delivery.ID: 5}})
	f.approve(rev.ID)

	f.set(ch, PathEnabled, "false")
	if sum := f.summary(ch); sum.Enabled || sum.Count != 0 || sum.Average != nil || len(sum.Aspects) != 0 || sum.Subject != SubjectCompany {
		t.Errorf("the summary while off = %+v, want only that it is off", sum)
	}
	if list, total := f.public(ch, 10, 0); total != 0 || len(list) != 0 {
		t.Errorf("the list while off holds %d of %d", len(list), total)
	}
	// An admin still reads and moderates what was collected
	if _, total, _ := f.svc.List(ctx, ListFilter{ChannelIDs: []uuid.UUID{ch}}, 10, 0); total != 1 {
		t.Errorf("the admin list while off holds %d, want the review kept", total)
	}
	f.set(ch, PathEnabled, "true")
	if sum := f.summary(ch); !sum.Enabled || sum.Count != 1 || !near(sum.Average, 5) {
		t.Errorf("the summary once back on = %+v", sum)
	}
	if list, total := f.public(ch, 10, 0); total != 1 || len(list) != 1 || list[0].ID != rev.ID {
		t.Errorf("the list once back on holds %d of %d", len(list), total)
	}

	if _, err := f.svc.Summary(ctx, uuid.Nil); !errors.Is(err, ErrChannelRequired) {
		t.Errorf("a summary with no channel: err = %v, want ErrChannelRequired", err)
	}
	if _, _, err := f.svc.PublicList(ctx, uuid.Nil, 10, 0); !errors.Is(err, ErrChannelRequired) {
		t.Errorf("a list with no channel: err = %v, want ErrChannelRequired", err)
	}
}
