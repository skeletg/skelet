package review

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
)

// A vote reaches only a review the request's storefront shows - one in moderation, rejected, or on another channel answers as if it weren't there, and takes no vote
func TestAVoteOnlyReachesAReviewTheChannelShows(t *testing.T) {
	f := newReviewFixture(t)
	here, elsewhere := f.channel(), f.channel()
	product, _ := f.product(f.productType())
	shown := f.approved(product, here, uuid.Nil, "shown", 0)
	foreign := f.approved(product, elsewhere, uuid.Nil, "another channel's", 0)
	pending := f.id(`INSERT INTO reviews (product_id, guest_name, channel_id, locale, title, status) VALUES ($1, 'G', $2, 'en', 'pending', 'pending') RETURNING id`, product, here)
	voter := f.customer(here)
	v := Voter{CustomerID: &voter}

	if counts, err := f.svc.VoteReview(on(here), v, shown, 1); err != nil || counts.Helpful != 1 {
		t.Fatalf("a vote on a shown review = %+v, %v - want it counted", counts, err)
	}
	for name, id := range map[string]uuid.UUID{"another channel's review": foreign, "a pending review": pending} {
		if _, err := f.svc.VoteReview(on(here), v, id, 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("a vote on %s = %v, want ErrNotFound", name, err)
		}
		if _, err := f.svc.GetPublishedReview(on(here), id); !errors.Is(err, ErrNotFound) {
			t.Errorf("reading %s as published = %v, want ErrNotFound", name, err)
		}
		if counts, _ := f.svc.GetVoteCountsByReviewIDs(context.Background(), []uuid.UUID{id}); counts[id].Helpful != 0 {
			t.Errorf("%s took the vote it refused: %+v", name, counts[id])
		}
	}
}

// The order is decided before the page is cut: "highest rated" pages through every review from the best down, where sorting a fetched page would only reorder the newest few. An unrated review comes last either way
func TestTheReviewListSortsAcrossPages(t *testing.T) {
	f := newReviewFixture(t)
	ch := f.channel()
	product, _ := f.product(f.productType())
	q := f.question(InputTypeRating1To5)
	// Inserted so that newest-first is 3, unrated, 5, 1 - no sort below happens to match it
	for i, r := range []struct {
		title  string
		rating int
	}{{"one", 1}, {"five", 5}, {"unrated", 0}, {"three", 3}} {
		id := f.approved(product, ch, q, r.title, r.rating)
		f.exec(`UPDATE reviews SET submitted_at = NOW() - make_interval(hours => $2) WHERE id = $1`, id, 10-i)
	}
	paged := func(sort Sort) []string {
		var titles []string
		for offset := int32(0); offset < 4; offset += 2 {
			rows, total, err := f.svc.ListReviewsForProduct(on(ch), product, ListOptions{Limit: 2, Offset: offset, Sort: sort})
			if err != nil || total != 4 {
				t.Fatalf("%s page at %d: total %d, %v", sort, offset, total, err)
			}
			for _, r := range rows {
				titles = append(titles, r.Title)
			}
		}
		return titles
	}
	for sort, want := range map[Sort][]string{
		SortNewest:  {"three", "unrated", "five", "one"},
		SortOldest:  {"one", "five", "unrated", "three"},
		SortHighest: {"five", "three", "one", "unrated"},
		SortLowest:  {"one", "three", "five", "unrated"},
	} {
		if got := paged(sort); !slices.Equal(got, want) {
			t.Errorf("%s across two pages = %v, want %v", sort, got, want)
		}
	}
	batch, err := f.svc.ListReviewsForProductIDs(on(ch), []uuid.UUID{product}, ListOptions{Limit: 2, Sort: SortHighest})
	if err != nil || len(batch[product]) != 2 || batch[product][0].Title != "five" || batch[product][1].Title != "three" {
		t.Errorf("the batched first page by highest = %+v, %v - want five then three", batch[product], err)
	}
}

// The card's count is every approved review, so it agrees with the list under it; the average and the star buckets only ever cover the rated ones
func TestAggregatesCountUnratedReviewsButAverageOnlyRatedOnes(t *testing.T) {
	f := newReviewFixture(t)
	ch := f.channel()
	product, _ := f.product(f.productType())
	q := f.question(InputTypeRating1To5)
	f.approved(product, ch, q, "rated", 4)
	f.approved(product, ch, q, "words only", 0)

	agg, err := f.svc.GetAggregates(on(ch), product)
	if err != nil {
		t.Fatal(err)
	}
	if _, total, _ := f.svc.ListReviewsForProduct(on(ch), product, ListOptions{Limit: 10}); agg.Count != 2 || int64(agg.Count) != total {
		t.Errorf("aggregate count = %d against a list of %d, want both 2", agg.Count, total)
	}
	if agg.OverallAverage == nil || *agg.OverallAverage != 4 || agg.Distribution != [5]int{0, 0, 0, 1, 0} {
		t.Errorf("average %v, distribution %v - want 4 over the one rated review", agg.OverallAverage, agg.Distribution)
	}
	unratedOnly, _ := f.product(f.productType())
	f.approved(unratedOnly, ch, q, "words only", 0)
	if agg, _ := f.svc.GetAggregates(on(ch), unratedOnly); agg.Count != 1 || agg.OverallAverage != nil {
		t.Errorf("a product with one unrated review = %+v, want a count of 1 and no average", agg)
	}
}

// A purchase is verified by an order that was confirmed and not cancelled since - including one in processing or partly shipped - of the product, of a variant of it, or of a member of the group it is. A line taken off the order doesn't count
func TestVerifiedPurchaseFollowsTheOrderStatusAndTheVariantBought(t *testing.T) {
	f := newReviewFixture(t)
	ch := f.channel()
	typeID := f.productType()
	buy := func(customer uuid.UUID, sku, status string, removed bool) {
		order := f.id(`INSERT INTO orders (channel_id, currency_code, customer_id, status) VALUES ($1, 'USD', $2, $3) RETURNING id`, ch, customer, status)
		line := f.id(`INSERT INTO order_lines (order_id, product_name, product_sku, unit_price, quantity, total_price) VALUES ($1, 'p', $2, 100, 1, 100) RETURNING id`, order, sku)
		if removed {
			f.exec(`UPDATE order_lines SET removed_at = NOW() WHERE id = $1`, line)
		}
	}
	for status, want := range map[string]bool{
		"confirmed": true, "processing": true, "partially_fulfilled": true, "fulfilled": true,
		"pending": false, "cancelled": false, "on_hold": false, "draft": false,
	} {
		product, sku := f.product(typeID)
		customer := f.customer(ch)
		buy(customer, sku, status, false)
		if got, err := f.svc.repo.HasCustomerPurchased(context.Background(), customer, product); err != nil || got != want {
			t.Errorf("an order in %s verifies the purchase = %v, %v - want %v", status, got, err, want)
		}
	}

	parent, _ := f.product(typeID)
	variant, variantSKU := f.product(typeID)
	f.exec(`INSERT INTO catalog_product_children (parent_id, child_id) VALUES ($1, $2)`, parent, variant)
	group, _ := f.product(typeID)
	member, memberSKU := f.product(typeID)
	f.exec(`INSERT INTO catalog_product_grouped_members (parent_id, member_id) VALUES ($1, $2)`, group, member)
	customer := f.customer(ch)
	buy(customer, variantSKU, "fulfilled", false)
	buy(customer, memberSKU, "fulfilled", false)
	for name, product := range map[string]uuid.UUID{"the configurable whose variant was bought": parent, "the variant itself": variant, "the group whose member was bought": group} {
		if got, err := f.svc.repo.HasCustomerPurchased(context.Background(), customer, product); err != nil || !got {
			t.Errorf("%s = %v, %v - want a verified purchase", name, got, err)
		}
	}

	returned, returnedSKU := f.product(typeID)
	buy(customer, returnedSKU, "fulfilled", true)
	if got, _ := f.svc.repo.HasCustomerPurchased(context.Background(), customer, returned); got {
		t.Error("a line removed from the order still verifies the purchase")
	}
}

// Rewriting a review is rewriting all of it: the language it is now in and whether the purchase still stands follow the new submission, and moderation starts over
func TestAResubmittedReviewTakesItsNewLanguageAndPurchaseState(t *testing.T) {
	f := newReviewFixture(t)
	ch := f.channel()
	typeID := f.productType()
	product, sku := f.product(typeID)
	customer := f.customer(ch)
	order := f.id(`INSERT INTO orders (channel_id, currency_code, customer_id, status) VALUES ($1, 'USD', $2, 'fulfilled') RETURNING id`, ch, customer)
	f.exec(`INSERT INTO order_lines (order_id, product_name, product_sku, unit_price, quantity, total_price) VALUES ($1, 'p', $2, 100, 1, 100)`, order, sku)

	submit := func(locale, title string) Review {
		rev, err := f.svc.SubmitReview(on(ch), typeID, SubmitReviewInput{ProductID: product, CustomerID: &customer, ChannelID: ch, Locale: locale, Title: title})
		if err != nil {
			t.Fatal(err)
		}
		return rev
	}
	first := submit("en", "Good")
	f.exec(`UPDATE reviews SET status = 'approved', moderator_note = 'ok' WHERE id = $1`, first.ID)
	second := submit("de", "Gut")
	if second.ID != first.ID || second.Locale != "de" || second.Title != "Gut" || second.Status != StatusPending || second.ModeratorNote != "" {
		t.Fatalf("the resubmission = %+v, want the same review in German, back in moderation with the old note cleared", second)
	}
	if !second.IsVerifiedPurchase {
		t.Fatal("the resubmission lost its verified purchase while the order stands")
	}
}

// A question reads in the page's locale, then its language, then the channel's default, then the install's, and only then as its slug - and a translation is stored under the canonical lowercase code whatever case it was sent in
func TestAQuestionReadsDownTheLocaleLadder(t *testing.T) {
	f := newReviewFixture(t)
	typeID := f.productType()
	ask := func(wordings map[string]string) uuid.UUID {
		q := f.question(InputTypeFreeText)
		for locale, label := range wordings {
			if _, err := f.svc.UpsertQuestionContent(context.Background(), QuestionContentInput{QuestionID: q, Locale: locale, Label: label}); err != nil {
				t.Fatal(err)
			}
		}
		f.exec(`INSERT INTO review_question_assignments (product_type_id, question_id) VALUES ($1, $2)`, typeID, q)
		return q
	}
	regional := ask(map[string]string{"DE-at": "österreichisch", "de": "deutsch", "fr": "français"})
	language := ask(map[string]string{" De ": "deutsch", "fr": "français", "en": "english"})
	channelDefault := ask(map[string]string{"fr": "français", "en": "english"})
	installDefault := ask(map[string]string{"en": "english"})
	unworded := ask(nil)
	f.svc.SetDefaultLocaleProvider(fixedLocale("en"))

	ctx := channel.WithChannel(context.Background(), &channel.Channel{ID: uuid.New(), DefaultLocale: "fr"})
	questions, err := f.svc.ListAssignedQuestionsLocalized(ctx, typeID, "de-AT")
	if err != nil {
		t.Fatal(err)
	}
	got := map[uuid.UUID]string{}
	for _, q := range questions {
		got[q.ID] = q.Content.Label
	}
	var slug string
	if err := f.conn.QueryRow(`SELECT slug FROM review_questions WHERE id = $1`, unworded).Scan(&slug); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		id   uuid.UUID
		want string
	}{
		"its own locale":        {regional, "österreichisch"},
		"its language":          {language, "deutsch"},
		"the channel's default": {channelDefault, "français"},
		"the install's default": {installDefault, "english"},
		"its slug":              {unworded, slug},
	} {
		if got[c.id] != c.want {
			t.Errorf("a de-at page read the question worded down to %s as %q, want %q", name, got[c.id], c.want)
		}
	}
}

type fixedLocale string

func (l fixedLocale) DefaultLocale(context.Context) (string, error) { return string(l), nil }

// A translation can be taken back, which is what lets its locale be deleted - but never the last one, or shoppers would be shown the slug
func TestAQuestionTranslationCanBeRemovedButNotTheLastOne(t *testing.T) {
	f := newReviewFixture(t)
	ctx := context.Background()
	q := f.question(InputTypeFreeText)
	for _, locale := range []string{"en", "de"} {
		if _, err := f.svc.UpsertQuestionContent(ctx, QuestionContentInput{QuestionID: q, Locale: locale, Label: locale}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.svc.UpsertQuestionContent(ctx, QuestionContentInput{QuestionID: q, Locale: "  ", Label: "x"}); !errors.Is(err, ErrLocaleRequired) {
		t.Errorf("a translation with no locale = %v, want ErrLocaleRequired", err)
	}
	if removed, err := f.svc.DeleteQuestionContent(ctx, q, "DE"); err != nil || !removed {
		t.Fatalf("removing the German wording = %v, %v", removed, err)
	}
	if removed, err := f.svc.DeleteQuestionContent(ctx, q, "de"); err != nil || removed {
		t.Errorf("removing it again = %v, %v - want nothing removed and no error", removed, err)
	}
	if _, err := f.svc.DeleteQuestionContent(ctx, q, "en"); !errors.Is(err, ErrLastTranslation) {
		t.Errorf("removing the last wording = %v, want ErrLastTranslation", err)
	}
	full, err := f.svc.GetQuestion(ctx, q)
	if err != nil || len(full.AllContent) != 1 || full.AllContent[0].Locale != "en" {
		t.Errorf("wordings left = %+v, %v - want English alone", full.AllContent, err)
	}
}

// A summary is written in one language, so a page is served its own locale's, its language's, or none - never another language's - and one whose reviews are gone is emptied rather than left quoting them
func TestASummaryIsServedInThePagesLanguageOrNotAtAll(t *testing.T) {
	f := newReviewFixture(t)
	ch := f.channel()
	product, _ := f.product(f.productType())
	for _, code := range []string{"de", "de-at", "fr"} {
		f.exec(`INSERT INTO locales (code, name) VALUES ($1, $1) ON CONFLICT DO NOTHING`, code)
	}
	ctx := context.Background()
	if err := f.svc.repo.UpsertProductSummary(ctx, SummaryKey{ProductID: product, ChannelID: ch, Locale: "de"}, "auf Deutsch", 3); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.repo.UpsertProductSummary(ctx, SummaryKey{ProductID: product, ChannelID: ch, Locale: "en"}, "in English", 3); err != nil {
		t.Fatal(err)
	}
	for locale, want := range map[string]string{"de": "auf Deutsch", "de-AT": "auf Deutsch", "en": "in English", "fr": "", "": ""} {
		if got, err := f.svc.GetProductSummary(on(ch), product, locale); err != nil || got != want {
			t.Errorf("the summary on a %q page = %q, %v - want %q", locale, got, err, want)
		}
	}
	if err := f.svc.repo.UpsertProductSummary(ctx, SummaryKey{ProductID: product, ChannelID: ch, Locale: "de-at"}, "auf Österreichisch", 3); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.GetProductSummary(on(ch), product, "de-at"); got != "auf Österreichisch" {
		t.Errorf("a de-at page with its own summary read %q", got)
	}

	f.svc.SetChannelLocaleProvider(fixedChannelLocales{"en", "fr"})
	if err := f.svc.MarkSummaryStale(ctx, product, ch); err != nil {
		t.Fatal(err)
	}
	stale, err := f.svc.repo.ListStaleSummaryIDs(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	var marked []string
	for _, k := range stale {
		if k.ProductID == product {
			marked = append(marked, k.Locale)
		}
	}
	slices.Sort(marked)
	if !slices.Equal(marked, []string{"en", "fr"}) {
		t.Errorf("stale summaries after a change = %v, want one per language the channel sells in (en, fr)", marked)
	}
	if err := f.svc.repo.ClearProductSummary(ctx, SummaryKey{ProductID: product, ChannelID: ch, Locale: "en"}, 1); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.GetProductSummary(on(ch), product, "en"); got != "" {
		t.Errorf("a cleared summary still reads %q", got)
	}
}

type fixedChannelLocales []string

func (l fixedChannelLocales) ChannelLocales(context.Context, uuid.UUID) ([]string, error) {
	return l, nil
}
