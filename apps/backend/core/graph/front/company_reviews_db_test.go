package front

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	model1 "github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	"github.com/skeletg/skelet/apps/backend/core/internal/configstore"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/config"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

// The storefront's company-review operations over the real service, settings and channels
type companyReviewAPI struct {
	t        *testing.T
	conn     *sql.DB
	channels *channel.Service
	cfg      *config.Service
	svc      *companyreview.Service
	r        *Resolver
}

// The languages a channel sells in, its default first - what wiring hands the service
func (a *companyReviewAPI) ChannelLocales(ctx context.Context, channelID uuid.UUID) ([]string, error) {
	sv, err := a.channels.GetByID(ctx, channelID)
	if err != nil {
		return nil, err
	}
	codes := []string{sv.DefaultLocale}
	for _, l := range sv.Locales {
		codes = append(codes, l.Code)
	}
	return codes, nil
}

func newCompanyReviewAPI(t *testing.T) *companyReviewAPI {
	conn := testdb.Require(t)
	q, tx := db.New(conn), txrunner.New(conn)
	a := &companyReviewAPI{t: t, conn: conn, channels: channel.NewService(channel.NewRepository(q, tx)), cfg: config.NewService(configstore.New(q))}
	a.svc = companyreview.NewService(companyreview.NewRepository(q), tx, a, companyreview.NewBuyers(q))
	a.svc.SetConfig(a.cfg)
	a.r = &Resolver{CompanyReviewSvc: a.svc, ChannelSvc: a.channels}
	return a
}

// A channel collecting company reviews under the subject, selling in the languages given - English alone when none is
func (a *companyReviewAPI) channel(subject companyreview.Subject, locales ...string) channel.Channel {
	a.t.Helper()
	for _, code := range locales {
		if _, err := a.conn.Exec(`INSERT INTO locales (code, name) VALUES ($1, $1) ON CONFLICT (code) DO NOTHING`, code); err != nil {
			a.t.Fatal(err)
		}
	}
	ch, err := a.channels.Create(a.t.Context(), channel.CreateChannelInput{Slug: "cr-" + uuid.NewString()[:8], Name: "Company reviews", CurrencyCode: "USD", DefaultLocale: "en", Locales: locales})
	if err != nil {
		a.t.Fatal(err)
	}
	a.set(ch.ID, companyreview.PathEnabled, "true")
	a.set(ch.ID, companyreview.PathSubject, string(subject))
	return ch
}

func (a *companyReviewAPI) set(channelID uuid.UUID, path, value string) {
	a.t.Helper()
	if _, err := a.cfg.Set(a.t.Context(), path, value, config.Scope{Kind: config.ScopeChannel, ChannelID: &channelID}); err != nil {
		a.t.Fatal(err)
	}
}

func (a *companyReviewAPI) id(query string, args ...any) uuid.UUID {
	a.t.Helper()
	var id uuid.UUID
	if err := a.conn.QueryRow(query, args...).Scan(&id); err != nil {
		a.t.Fatal(err)
	}
	return id
}

func (a *companyReviewAPI) customer(channelID uuid.UUID) uuid.UUID {
	group := a.id(`SELECT id FROM customer_groups LIMIT 1`)
	return a.id(`INSERT INTO customers (email, password_hash, customer_group_id, channel_id, first_name, last_name) VALUES ($1, 'x', $2, $3, 'Mila', 'Jovanović') RETURNING id`,
		"cr-"+uuid.NewString()[:8]+"@example.invalid", group, channelID)
}

func (a *companyReviewAPI) order(channelID uuid.UUID, customerID *uuid.UUID, email, status string) uuid.UUID {
	return a.id(`INSERT INTO orders (channel_id, customer_id, email, status, currency_code, billing_first_name, billing_last_name)
	             VALUES ($1, $2, $3, $4, 'USD', 'Greta', 'Guest') RETURNING id`, channelID, customerID, email, status)
}

// A request to the channel's storefront: from nobody, or from the customer given, on a page in the locale given
func (a *companyReviewAPI) request(ch channel.Channel, customerID *uuid.UUID, pageLocale string) context.Context {
	ctx := channel.WithChannel(a.t.Context(), &ch)
	if customerID != nil {
		ctx = auth.WithCustomer(ctx, &auth.CustomerClaims{CustomerID: *customerID, ChannelID: ch.ID})
	}
	if pageLocale != "" {
		ctx = locale.WithLocale(ctx, pageLocale)
	}
	return ctx
}

func (a *companyReviewAPI) submit(ctx context.Context, in model.SubmitCompanyReviewInput) (*model.MyCompanyReview, error) {
	return (&mutationResolver{a.r}).SubmitCompanyReview(ctx, in)
}

func (a *companyReviewAPI) form(ctx context.Context, orderID, guestEmail, pageLocale *string) *model.CompanyReviewForm {
	a.t.Helper()
	form, err := (&queryResolver{a.r}).CompanyReviewForm(ctx, orderID, guestEmail, pageLocale)
	if err != nil {
		a.t.Fatalf("companyReviewForm: %v", err)
	}
	return form
}

func (a *companyReviewAPI) approve(id string) {
	a.t.Helper()
	if _, err := a.svc.Approve(a.t.Context(), uuid.MustParse(id), auth.Actor{}, ""); err != nil {
		a.t.Fatal(err)
	}
}

func strPtr(s string) *string { return &s }

// 2.4, 1.4, 3.10: a guest writes with the guest order page's credential, and every way of not holding it answers the same
func TestAGuestReviewsThroughTheirOrdersCredential(t *testing.T) {
	a := newCompanyReviewAPI(t)
	ch, elsewhere := a.channel(companyreview.SubjectOrder), a.channel(companyreview.SubjectOrder)
	order := a.order(ch.ID, nil, "Greta.Guest@example.invalid", "fulfilled")
	foreign := a.order(elsewhere.ID, nil, "greta.guest@example.invalid", "fulfilled")
	anonymous := a.request(ch, nil, "")

	// Every miss - a wrong address, an order that isn't there, something that isn't an id, another channel's order,
	// no address at all - is the one refusal with the one code
	for what, in := range map[string]model.SubmitCompanyReviewInput{
		"a wrong email":           {OrderID: strPtr(order.String()), GuestEmail: strPtr("someone@example.invalid"), Rating: 5},
		"a missing order":         {OrderID: strPtr(uuid.NewString()), GuestEmail: strPtr("greta.guest@example.invalid"), Rating: 5},
		"an id that isn't one":    {OrderID: strPtr("ORD-000001"), GuestEmail: strPtr("greta.guest@example.invalid"), Rating: 5},
		"another channel's order": {OrderID: strPtr(foreign.String()), GuestEmail: strPtr("greta.guest@example.invalid"), Rating: 5},
		"no email":                {OrderID: strPtr(order.String()), Rating: 5},
		"no order":                {GuestEmail: strPtr("greta.guest@example.invalid"), Rating: 5},
	} {
		_, err := a.submit(anonymous, in)
		if !errors.Is(err, companyreview.ErrOrderNotEligible) || apperr.CodeOf(err) != "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE" {
			t.Errorf("%s: err = %v (%s), want COMPANY_REVIEW_ORDER_NOT_ELIGIBLE", what, err, apperr.CodeOf(err))
		}
		form := a.form(anonymous, in.OrderID, in.GuestEmail, nil)
		if form.CanWrite || form.Refusal == nil || *form.Refusal != "COMPANY_REVIEW_ORDER_NOT_ELIGIBLE" || form.Existing != nil {
			t.Errorf("%s: the form = %+v, want the same refusal", what, form)
		}
	}
	var stored int
	if err := a.conn.QueryRow(`SELECT COUNT(*) FROM company_reviews WHERE channel_id IN ($1, $2)`, ch.ID, elsewhere.ID).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("%d reviews stored from refused submissions (%v)", stored, err)
	}

	// The order's id with its address, however typed, is the credential
	mine, err := a.submit(anonymous, model.SubmitCompanyReviewInput{OrderID: strPtr(order.String()), GuestEmail: strPtr(" greta.guest@EXAMPLE.invalid "), Rating: 4, Comment: strPtr(" Arrived early ")})
	if err != nil {
		t.Fatal(err)
	}
	if mine.Status != model1.CompanyReviewStatusPending || mine.Subject != model1.CompanyReviewSubjectOrder || !mine.Editable || mine.Rating != 4 || mine.Comment != "Arrived early" || mine.OrderNumber == nil || *mine.OrderNumber == "" {
		t.Errorf("stored as %+v, want a pending review of the order", mine)
	}
	form := a.form(anonymous, strPtr(order.String()), strPtr("greta.guest@example.invalid"), nil)
	if !form.CanWrite || form.Refusal != nil || form.Existing == nil || form.Existing.ID != mine.ID || !form.Existing.Editable {
		t.Errorf("the guest's form = %+v, want their review to change", form)
	}
	// The channel the order was placed on is the only one that takes it
	if _, err := a.submit(a.request(elsewhere, nil, ""), model.SubmitCompanyReviewInput{OrderID: strPtr(order.String()), GuestEmail: strPtr("greta.guest@example.invalid"), Rating: 5}); !errors.Is(err, companyreview.ErrOrderNotEligible) {
		t.Errorf("this channel's order reviewed from another: err = %v", err)
	}
}

// 2.1, 2.5: a customer writes as themselves; a visitor who is nobody, or signed in elsewhere, is told to sign in
func TestACustomerReviewsTheCompanyAsThemselves(t *testing.T) {
	a := newCompanyReviewAPI(t)
	ch, elsewhere := a.channel(companyreview.SubjectCompany), a.channel(companyreview.SubjectCompany)
	buyer, visitor, foreigner := a.customer(ch.ID), a.customer(ch.ID), a.customer(elsewhere.ID)
	a.order(ch.ID, &buyer, "account@example.invalid", "fulfilled")

	for what, tc := range map[string]struct {
		ctx  context.Context
		code string
	}{
		"nobody":                      {a.request(ch, nil, ""), "COMPANY_REVIEW_SIGN_IN_REQUIRED"},
		"a session for another store": {channel.WithChannel(auth.WithCustomer(t.Context(), &auth.CustomerClaims{CustomerID: foreigner, ChannelID: elsewhere.ID}), &ch), "COMPANY_REVIEW_SIGN_IN_REQUIRED"},
		"a customer who never bought": {a.request(ch, &visitor, ""), "COMPANY_REVIEW_PURCHASE_REQUIRED"},
	} {
		if _, err := a.submit(tc.ctx, model.SubmitCompanyReviewInput{Rating: 5}); apperr.CodeOf(err) != tc.code {
			t.Errorf("%s: submit err = %v, want %s", what, err, tc.code)
		}
		if form := a.form(tc.ctx, nil, nil, nil); form.CanWrite || form.Refusal == nil || *form.Refusal != tc.code || form.Subject != model1.CompanyReviewSubjectCompany {
			t.Errorf("%s: the form = %+v, want refusal %s", what, form, tc.code)
		}
	}

	signedIn := a.request(ch, &buyer, "")
	if form := a.form(signedIn, nil, nil, nil); !form.CanWrite || form.Refusal != nil || form.Existing != nil {
		t.Fatalf("a buyer's form = %+v, want it open and empty", form)
	}
	// A signed-in customer is who they are: an address sent along names nobody else
	mine, err := a.submit(signedIn, model.SubmitCompanyReviewInput{Rating: 5, GuestEmail: strPtr("someone@example.invalid")})
	if err != nil || mine.Subject != model1.CompanyReviewSubjectCompany || mine.OrderNumber != nil {
		t.Fatalf("a buyer's review = %+v, %v", mine, err)
	}
	a.set(ch.ID, companyreview.PathEnabled, "false")
	if _, err := a.submit(signedIn, model.SubmitCompanyReviewInput{Rating: 4}); apperr.CodeOf(err) != "COMPANY_REVIEWS_DISABLED" {
		t.Errorf("writing while off: err = %v, want COMPANY_REVIEWS_DISABLED", err)
	}
	if form := a.form(signedIn, nil, nil, nil); form.CanWrite || *form.Refusal != "COMPANY_REVIEWS_DISABLED" {
		t.Errorf("the form while off = %+v", form)
	}
}

// 3.6, 3.7: the review keeps the page's locale - the one the form names when the channel sells in it, else the
// request's - and the form's aspects are labelled for it
func TestTheReviewKeepsThePagesLocale(t *testing.T) {
	a := newCompanyReviewAPI(t)
	ch := a.channel(companyreview.SubjectOrder, "en", "de")
	aspects, err := a.svc.SaveAspects(t.Context(), ch.ID, []companyreview.AspectInput{{Labels: map[string]string{"en": "Delivery", "de": "Lieferung"}, IsRequired: true}})
	if err != nil {
		t.Fatal(err)
	}
	buyer := a.customer(ch.ID)
	rated := []*model.CompanyReviewAspectRatingInput{{AspectID: aspects[0].ID.String(), Rating: 4}}

	for _, tc := range []struct {
		what, requestLocale string
		formLocale          *string
		want                string
	}{
		{"the form's locale, one the channel sells in", "en", strPtr("de"), "de"},
		{"the form's locale in another case", "en", strPtr("DE"), "de"},
		{"a locale the channel doesn't sell in", "en", strPtr("fr"), "en"},
		{"a locale the channel doesn't sell in, on a German request", "de", strPtr("xx"), "de"},
		{"no locale named, a German request", "de", nil, "de"},
		{"no locale named, an English request", "en", nil, "en"},
	} {
		order := a.order(ch.ID, &buyer, "account@example.invalid", "fulfilled")
		ctx := a.request(ch, &buyer, tc.requestLocale)
		mine, err := a.submit(ctx, model.SubmitCompanyReviewInput{OrderID: strPtr(order.String()), Rating: 5, AspectRatings: rated, Locale: tc.formLocale})
		if err != nil {
			t.Fatalf("%s: %v", tc.what, err)
		}
		if mine.Locale != tc.want {
			t.Errorf("%s: stored as %q, want %q", tc.what, mine.Locale, tc.want)
		}
		wantLabel := map[string]string{"en": "Delivery", "de": "Lieferung"}[tc.want]
		if len(mine.AspectRatings) != 1 || mine.AspectRatings[0].Aspect.Label != wantLabel || mine.AspectRatings[0].Rating != 4 {
			t.Errorf("%s: the rated aspect = %+v, want %q rated 4", tc.what, mine.AspectRatings, wantLabel)
		}
		form := a.form(ctx, strPtr(order.String()), nil, tc.formLocale)
		if len(form.Aspects) != 1 || form.Aspects[0].Label != wantLabel || !form.Aspects[0].IsRequired || form.Existing == nil {
			t.Errorf("%s: the form's aspects = %+v, want %q", tc.what, form.Aspects, wantLabel)
		}
	}

	// An aspect rated twice, or one that is no id at all, is not one the form asks about
	order := a.order(ch.ID, &buyer, "account@example.invalid", "fulfilled")
	ctx := a.request(ch, &buyer, "en")
	for what, ratings := range map[string][]*model.CompanyReviewAspectRatingInput{
		"rated twice": {rated[0], {AspectID: aspects[0].ID.String(), Rating: 1}},
		"not an id":   {{AspectID: "delivery", Rating: 3}},
	} {
		if _, err := a.submit(ctx, model.SubmitCompanyReviewInput{OrderID: strPtr(order.String()), Rating: 5, AspectRatings: ratings}); apperr.CodeOf(err) != "COMPANY_REVIEW_UNKNOWN_ASPECT" {
			t.Errorf("an aspect %s: err = %v, want COMPANY_REVIEW_UNKNOWN_ASPECT", what, err)
		}
	}
	if _, err := a.submit(ctx, model.SubmitCompanyReviewInput{OrderID: strPtr(order.String()), Rating: 5}); apperr.CodeOf(err) != "COMPANY_REVIEW_ASPECT_REQUIRED" {
		t.Errorf("a required aspect left out: err = %v", err)
	}
	if _, err := a.submit(ctx, model.SubmitCompanyReviewInput{OrderID: strPtr(order.String()), Rating: 0, AspectRatings: rated}); apperr.CodeOf(err) != "COMPANY_REVIEW_RATING_REQUIRED" {
		t.Errorf("no overall rating: err = %v", err)
	}
	long := strings.Repeat("ж", companyreview.MaxCommentLen+1)
	if _, err := a.submit(ctx, model.SubmitCompanyReviewInput{OrderID: strPtr(order.String()), Rating: 5, AspectRatings: rated, Comment: &long}); apperr.CodeOf(err) != "COMPANY_REVIEW_FIELD_TOO_LONG" {
		t.Errorf("a comment one character over: err = %v", err)
	}
}

// 7.1, 7.2, 7.10, 3.10: the public summary and list - no rating until a review is approved, then the approved ones
func TestTheStorefrontReadsTheChannelsRating(t *testing.T) {
	a := newCompanyReviewAPI(t)
	ch := a.channel(companyreview.SubjectCompany, "en", "de")
	q := &queryResolver{a.r}
	aspects, err := a.svc.SaveAspects(t.Context(), ch.ID, []companyreview.AspectInput{
		{Labels: map[string]string{"en": "Delivery", "de": "Lieferung"}},
		{Labels: map[string]string{"en": "Packaging"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	english, german := a.request(ch, nil, "en"), a.request(ch, nil, "de-AT")

	// 7.10: no approved review is no rating - null, not 0 - and five empty star counts
	sum, err := q.CompanyReviewSummary(english)
	if err != nil {
		t.Fatal(err)
	}
	if !sum.Enabled || sum.Subject != model1.CompanyReviewSubjectCompany || sum.Count != 0 || sum.Average != nil || len(sum.Distribution) != 5 {
		t.Errorf("the summary before any review = %+v (average %v), want no rating", sum, sum.Average)
	}
	if len(sum.Aspects) != 2 || sum.Aspects[0].Average != nil || sum.Aspects[0].Aspect.Label != "Delivery" {
		t.Errorf("the summary's aspects before any review = %+v", sum.Aspects)
	}
	if page, err := q.CompanyReviews(english, nil, nil); err != nil || page.Total != 0 || page.Items == nil || len(page.Items) != 0 {
		t.Errorf("the list before any review = %+v, %v", page, err)
	}

	buyer := a.customer(ch.ID)
	a.order(ch.ID, &buyer, "account@example.invalid", "fulfilled")
	guestOrder := a.order(ch.ID, nil, "greta.guest@example.invalid", "fulfilled")
	five, err := a.submit(a.request(ch, &buyer, "de"), model.SubmitCompanyReviewInput{Rating: 5, Comment: strPtr("Sehr gut"), AspectRatings: []*model.CompanyReviewAspectRatingInput{{AspectID: aspects[0].ID.String(), Rating: 4}}})
	if err != nil {
		t.Fatal(err)
	}
	two, err := a.submit(english, model.SubmitCompanyReviewInput{OrderID: strPtr(guestOrder.String()), GuestEmail: strPtr("greta.guest@example.invalid"), Rating: 2})
	if err != nil {
		t.Fatal(err)
	}
	// Written and waiting: still nothing to show
	if sum, _ := q.CompanyReviewSummary(english); sum.Count != 0 || sum.Average != nil {
		t.Errorf("the summary with reviews waiting = %+v", sum)
	}
	a.approve(five.ID)
	a.approve(two.ID)
	if _, err := a.svc.Reply(t.Context(), uuid.MustParse(two.ID), auth.Actor{}, "We are sorry"); err != nil {
		t.Fatal(err)
	}

	sum, err = q.CompanyReviewSummary(german)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Count != 2 || sum.Average == nil || *sum.Average != 3.5 || len(sum.Distribution) != 5 || sum.Distribution[1] != 1 || sum.Distribution[4] != 1 {
		t.Errorf("the summary = %+v (average %v), want 2 reviews averaging 3.5", sum, sum.Average)
	}
	// On a de-AT page an aspect is labelled in German when it has a German label, and in the channel's default when not
	if d, p := sum.Aspects[0], sum.Aspects[1]; d.Aspect.Label != "Lieferung" || d.Average == nil || *d.Average != 4 || d.Count != 1 || p.Aspect.Label != "Packaging" || p.Average != nil {
		t.Errorf("the summary's aspects = %+v, %+v", d, p)
	}

	page, err := q.CompanyReviews(german, nil, nil)
	if err != nil || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("the list = %+v, %v", page, err)
	}
	newest, older := page.Items[0], page.Items[1]
	if newest.ID != two.ID || newest.AuthorName != "Greta G." || !newest.VerifiedBuyer || newest.Reply == nil || *newest.Reply != "We are sorry" || newest.RepliedAt == nil || len(newest.AspectRatings) != 0 {
		t.Errorf("the guest's review as listed = %+v", newest)
	}
	if older.ID != five.ID || older.AuthorName != "Mila J." || older.Locale != "de" || older.Comment != "Sehr gut" || len(older.AspectRatings) != 1 || older.AspectRatings[0].Aspect.Label != "Lieferung" || older.AspectRatings[0].Rating != 4 {
		t.Errorf("the customer's review as listed = %+v", older)
	}
	one, off := int32(1), int32(1)
	if page, err := q.CompanyReviews(english, &one, &off); err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != five.ID {
		t.Errorf("the second page of one = %+v, %v", page, err)
	}

	// 8.2: off, the block has nothing to render
	a.set(ch.ID, companyreview.PathEnabled, "false")
	if sum, err := q.CompanyReviewSummary(english); err != nil || sum.Enabled || sum.Count != 0 || sum.Average != nil || len(sum.Distribution) != 5 || len(sum.Aspects) != 0 {
		t.Errorf("the summary while off = %+v, %v", sum, err)
	}
	if page, err := q.CompanyReviews(english, nil, nil); err != nil || page.Total != 0 || len(page.Items) != 0 {
		t.Errorf("the list while off = %+v, %v", page, err)
	}
}

// 3.9: a request that resolves no channel is refused by every operation, before anything is read
func TestCompanyReviewsNeedAChannel(t *testing.T) {
	r := &Resolver{} // no service at all: the refusal comes first
	q, m := &queryResolver{r}, &mutationResolver{r}
	ctx := auth.WithCustomer(context.Background(), &auth.CustomerClaims{CustomerID: uuid.New(), ChannelID: uuid.New()})
	for what, call := range map[string]func() error{
		"companyReviewSummary": func() error { _, err := q.CompanyReviewSummary(ctx); return err },
		"companyReviews":       func() error { _, err := q.CompanyReviews(ctx, nil, nil); return err },
		"companyReviewForm":    func() error { _, err := q.CompanyReviewForm(ctx, nil, nil, nil); return err },
		"submitCompanyReview": func() error {
			_, err := m.SubmitCompanyReview(ctx, model.SubmitCompanyReviewInput{Rating: 5})
			return err
		},
	} {
		if err := call(); apperr.CodeOf(err) != "STORE_REQUIRED" {
			t.Errorf("%s with no channel: err = %v, want STORE_REQUIRED", what, err)
		}
	}
}

type recordingLimiter struct {
	keys  []string
	allow bool
}

func (l *recordingLimiter) Allow(_ context.Context, key string) bool {
	l.keys = append(l.keys, key)
	return l.allow
}

// A guest's tries are paced by the address they claim, so rotating source addresses buys no more guesses at an order
func TestAGuestsTriesArePacedByTheirAddress(t *testing.T) {
	a := newCompanyReviewAPI(t)
	ch := a.channel(companyreview.SubjectOrder)
	order := a.order(ch.ID, nil, "greta.guest@example.invalid", "fulfilled")
	limiter := &recordingLimiter{}
	a.r.AuthLimiter = limiter
	anonymous := a.request(ch, nil, "")
	in := model.SubmitCompanyReviewInput{OrderID: strPtr(order.String()), GuestEmail: strPtr(" Greta.Guest@Example.invalid "), Rating: 5}

	if _, err := a.submit(anonymous, in); !errors.Is(err, ErrRateLimited) {
		t.Errorf("a guest over the budget: submit err = %v, want ErrRateLimited", err)
	}
	if _, err := (&queryResolver{a.r}).CompanyReviewForm(anonymous, in.OrderID, in.GuestEmail, nil); !errors.Is(err, ErrRateLimited) {
		t.Errorf("a guest over the budget: form err = %v, want ErrRateLimited", err)
	}
	for _, key := range limiter.keys {
		if key != "company_review_guest_email:greta.guest@example.invalid" {
			t.Errorf("paced under %q, want the address, lowercase", key)
		}
	}
	if len(limiter.keys) != 2 {
		t.Errorf("the limiter was asked %d times, want once per call", len(limiter.keys))
	}

	// A signed-in customer isn't paced by an address they don't write under
	limiter.keys = nil
	buyer := a.customer(ch.ID)
	mine := a.order(ch.ID, &buyer, "account@example.invalid", "fulfilled")
	if _, err := a.submit(a.request(ch, &buyer, ""), model.SubmitCompanyReviewInput{OrderID: strPtr(mine.String()), GuestEmail: in.GuestEmail, Rating: 5}); err != nil || len(limiter.keys) != 0 {
		t.Errorf("a customer's submission: err = %v, limiter asked %v", err, limiter.keys)
	}
}
