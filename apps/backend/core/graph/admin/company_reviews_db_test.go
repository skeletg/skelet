package admin

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	adminpkg "github.com/skeletg/skelet/apps/backend/core/internal/admin"
	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	db "github.com/skeletg/skelet/apps/backend/core/internal/db/sqlc"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	"github.com/skeletg/skelet/apps/backend/core/lib/txrunner"
)

func crStr(s string) *string { return &s }

type englishOnly struct{}

func (englishOnly) ChannelLocales(context.Context, uuid.UUID) ([]string, error) {
	return []string{"en"}, nil
}

// Two channels with a company review each, and the admin operations over the real service and the real grants
type companyReviewAdmin struct {
	t      *testing.T
	conn   *sql.DB
	f      escalationFixture
	q      *queryResolver
	m      *mutationResolver
	svc    *companyreview.Service
	mine   uuid.UUID
	theirs uuid.UUID
	// A pending review on each channel; mine rates the channel's one aspect
	mineReview   uuid.UUID
	theirsReview uuid.UUID
	aspect       uuid.UUID
}

func newCompanyReviewAdmin(t *testing.T) *companyReviewAdmin {
	f := newEscalationFixture(t)
	conn := testdb.Require(t)
	a := &companyReviewAdmin{t: t, conn: conn, f: f}
	a.svc = companyreview.NewService(companyreview.NewRepository(db.New(conn)), txrunner.New(conn), englishOnly{}, companyreview.NewBuyers(db.New(conn)))
	r := &Resolver{AdminSvc: f.svc, CompanyReviewSvc: a.svc}
	a.q, a.m = &queryResolver{r}, &mutationResolver{r}

	a.mine, a.theirs = a.channel(), a.channel()
	aspects, err := a.svc.SaveAspects(t.Context(), a.mine, []companyreview.AspectInput{{Labels: map[string]string{"en": "Delivery"}}})
	if err != nil {
		t.Fatal(err)
	}
	a.aspect = aspects[0].ID
	a.mineReview, a.theirsReview = a.review(a.mine, 4), a.review(a.theirs, 2)
	if _, err := conn.Exec(`INSERT INTO company_review_aspect_ratings (review_id, aspect_id, rating) VALUES ($1, $2, 5)`, a.mineReview, a.aspect); err != nil {
		t.Fatal(err)
	}
	return a
}

func (a *companyReviewAdmin) id(query string, args ...any) uuid.UUID {
	a.t.Helper()
	var id uuid.UUID
	if err := a.conn.QueryRow(query, args...).Scan(&id); err != nil {
		a.t.Fatal(err)
	}
	return id
}

func (a *companyReviewAdmin) channel() uuid.UUID {
	return a.id(`INSERT INTO channels (slug, name, currency_code, is_active) VALUES ($1, 'CR', 'USD', true) RETURNING id`, "cra-"+uuid.NewString()[:8])
}

func (a *companyReviewAdmin) review(channelID uuid.UUID, rating int) uuid.UUID {
	group := a.id(`SELECT id FROM customer_groups LIMIT 1`)
	customer := a.id(`INSERT INTO customers (email, password_hash, customer_group_id, channel_id) VALUES ($1, 'x', $2, $3) RETURNING id`,
		"cra-"+uuid.NewString()[:8]+"@example.invalid", group, channelID)
	return a.id(`INSERT INTO company_reviews (channel_id, subject, customer_id, author_name, rating, locale) VALUES ($1, 'company', $2, 'Mila J.', $3, 'en') RETURNING id`,
		channelID, customer, rating)
}

// An admin holding the permissions on my channel and nowhere else
func (a *companyReviewAdmin) adminOnMine(perms ...string) (uuid.UUID, context.Context) {
	scopes := make([]adminpkg.RolePermissionScopeInput, len(perms))
	for i, slug := range perms {
		scopes[i] = adminpkg.RolePermissionScopeInput{PermissionSlug: slug, ChannelID: &a.mine}
	}
	return a.f.admin(a.t, a.f.role(a.t, scopes...))
}

// An integration's token holding the permissions on my channel and nowhere else
func (a *companyReviewAdmin) tokenOnMine(perms ...string) (uuid.UUID, context.Context) {
	id := a.id(`INSERT INTO integrations (name, token_hash) VALUES ('ERP sync', $1) RETURNING id`, uuid.NewString())
	held := map[string]struct{}{}
	for _, slug := range perms {
		held[slug] = struct{}{}
	}
	return id, auth.WithApiToken(context.Background(), &auth.ApiTokenClaims{TokenID: id, Name: "ERP sync", Permissions: held, ChannelID: &a.mine})
}

// Every operation, each aimed at the review or the channel given - what a caller with no business there must be refused
func (a *companyReviewAdmin) operations(ctx context.Context, review, channel uuid.UUID) map[string]error {
	ch := channel.String()
	call := func(_ any, err error) error { return err }
	return map[string]error{
		"companyReviews":           call(a.q.CompanyReviews(ctx, &model.CompanyReviewFilter{ChannelID: &ch}, nil, nil)),
		"companyReview":            call(a.q.CompanyReview(ctx, review.String())),
		"companyReviewAspects":     call(a.q.CompanyReviewAspects(ctx, ch)),
		"approveCompanyReview":     call(a.m.ApproveCompanyReview(ctx, review.String(), nil)),
		"rejectCompanyReview":      call(a.m.RejectCompanyReview(ctx, review.String(), nil)),
		"replyToCompanyReview":     call(a.m.ReplyToCompanyReview(ctx, review.String(), "Thanks")),
		"saveCompanyReviewAspects": call(a.m.SaveCompanyReviewAspects(ctx, ch, []*model.CompanyReviewAspectInput{})),
	}
}

func (a *companyReviewAdmin) status(id uuid.UUID) string {
	a.t.Helper()
	var status string
	if err := a.conn.QueryRow(`SELECT status || CASE WHEN reply IS NULL THEN '' ELSE '+reply' END FROM company_reviews WHERE id = $1`, id).Scan(&status); err != nil {
		a.t.Fatal(err)
	}
	return status
}

// 6.7: nobody without the permission on the review's channel gets anything, and an anonymous caller gets nothing at all
func TestCompanyReviewOperationsAreRefusedWithoutThePermission(t *testing.T) {
	a := newCompanyReviewAdmin(t)
	_, unrelated := a.adminOnMine("orders.view")
	_, everything := a.adminOnMine("reviews.view", "reviews.moderate", "reviews.manage")

	for who, tc := range map[string]struct {
		ctx             context.Context
		review, channel uuid.UUID
		want            error
	}{
		"an anonymous caller":                         {context.Background(), a.mineReview, a.mine, auth.ErrUnauthenticated},
		"an admin with no review permission":          {unrelated, a.mineReview, a.mine, auth.ErrForbidden},
		"an admin of another channel, on this review": {everything, a.theirsReview, a.theirs, auth.ErrForbidden},
	} {
		for op, err := range a.operations(tc.ctx, tc.review, tc.channel) {
			if !errors.Is(err, tc.want) {
				t.Errorf("%s calling %s: err = %v, want %v", who, op, err, tc.want)
			}
		}
	}
	if got := a.status(a.mineReview) + " / " + a.status(a.theirsReview); got != "pending / pending" {
		t.Errorf("after the refused calls the reviews stand %s, want both untouched", got)
	}
	if n := len(a.mustAspects(a.mine)); n != 1 {
		t.Errorf("after the refused saves my channel has %d aspects, want its one", n)
	}

	// Each permission opens what it names and no more
	_, viewer := a.adminOnMine("reviews.view")
	for op, err := range a.operations(viewer, a.mineReview, a.mine) {
		reads := op == "companyReviews" || op == "companyReview" || op == "companyReviewAspects"
		if reads && err != nil {
			t.Errorf("reviews.view calling %s: %v", op, err)
		}
		if !reads && !errors.Is(err, auth.ErrForbidden) {
			t.Errorf("reviews.view calling %s: err = %v, want ErrForbidden", op, err)
		}
	}
	_, moderator := a.adminOnMine("reviews.view", "reviews.moderate")
	if _, err := a.m.SaveCompanyReviewAspects(moderator, a.mine.String(), []*model.CompanyReviewAspectInput{}); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("reviews.moderate saving aspects: err = %v, want ErrForbidden", err)
	}
	if got := a.status(a.mineReview); got != "pending" {
		t.Errorf("after a viewer's calls my review stands %s", got)
	}
}

func (a *companyReviewAdmin) mustAspects(channelID uuid.UUID) []companyreview.Aspect {
	a.t.Helper()
	aspects, err := a.svc.Aspects(a.t.Context(), channelID)
	if err != nil {
		a.t.Fatal(err)
	}
	return aspects
}

// 6.1, 6.4: the list is the caller's channels' reviews, and an opened review shows its aspect ratings
func TestAnAdminReadsTheirChannelsCompanyReviews(t *testing.T) {
	a := newCompanyReviewAdmin(t)
	_, viewer := a.adminOnMine("reviews.view")

	page, err := a.q.CompanyReviews(viewer, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if page.TotalCount != 1 || len(page.Items) != 1 || page.Items[0].ID != a.mineReview.String() {
		t.Fatalf("the list = %d of %d, want my channel's one review", len(page.Items), page.TotalCount)
	}
	if c := page.Counts; c.Pending != 1 || c.Approved != 0 || c.Rejected != 0 || c.Total != 1 {
		t.Errorf("the tiles = %+v, want one pending", c)
	}
	item := page.Items[0]
	if item.ChannelID != a.mine.String() || item.Rating != 4 || item.Status != model.CompanyReviewStatusPending || item.Subject != model.CompanyReviewSubjectCompany || item.Locale != "en" ||
		item.AuthorName != "Mila J." || item.OrderID != nil || item.OrderNumber != nil || item.CustomerID == nil || item.Revision != 1 {
		t.Errorf("the listed review = %+v", item)
	}

	// The filters reach the server, and a tile says what its status lists
	approved := model.CompanyReviewStatusApproved
	four, five := int32(4), int32(5)
	for what, tc := range map[string]struct {
		filter *model.CompanyReviewFilter
		want   int32
	}{
		"status approved": {&model.CompanyReviewFilter{Status: &approved}, 0},
		"rating 4":        {&model.CompanyReviewFilter{Rating: &four}, 1},
		"rating 5":        {&model.CompanyReviewFilter{Rating: &five}, 0},
		"locale EN":       {&model.CompanyReviewFilter{Locale: crStr("EN")}, 1},
		"locale de":       {&model.CompanyReviewFilter{Locale: crStr("de")}, 0},
	} {
		got, err := a.q.CompanyReviews(viewer, tc.filter, nil, nil)
		if err != nil || got.TotalCount != tc.want || int32(len(got.Items)) != tc.want {
			t.Errorf("%s lists %d of %d (%v), want %d", what, len(got.Items), got.TotalCount, err, tc.want)
		}
	}
	if got, _ := a.q.CompanyReviews(viewer, &model.CompanyReviewFilter{Status: &approved}, nil, nil); got.Counts.Pending != 1 || got.Counts.Approved != got.TotalCount {
		t.Errorf("filtered to approved: tiles %+v, total %d - want the tiles unchanged by the status and the total equal to its tile", got.Counts, got.TotalCount)
	}

	// 6.4: opened, with what it says about each aspect
	detail, err := a.q.CompanyReview(viewer, a.mineReview.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.AspectRatings) != 1 || detail.AspectRatings[0].Rating != 5 || detail.AspectRatings[0].Aspect.ID != a.aspect.String() || detail.AspectRatings[0].Aspect.Label != "Delivery" {
		t.Errorf("the opened review's aspect ratings = %+v, want Delivery rated 5", detail.AspectRatings)
	}
	if _, err := a.q.CompanyReview(viewer, uuid.NewString()); apperr.CodeOf(err) != "COMPANY_REVIEW_NOT_FOUND" {
		t.Errorf("a review that isn't there: err = %v, want COMPANY_REVIEW_NOT_FOUND", err)
	}
	if _, err := a.q.CompanyReview(viewer, "nope"); err == nil {
		t.Error("an id that isn't one was accepted")
	}

	aspects, err := a.q.CompanyReviewAspects(viewer, a.mine.String())
	if err != nil || len(aspects) != 1 || aspects[0].Label != "Delivery" || aspects[0].RatingCount != 1 || aspects[0].RetiredAt != nil || len(aspects[0].Labels) != 1 || aspects[0].Labels[0].Locale != "en" {
		t.Errorf("my channel's aspects = %+v, %v", aspects, err)
	}

	// An admin of every channel sees both
	_, global := a.f.admin(t, a.f.role(t, adminpkg.RolePermissionScopeInput{PermissionSlug: "reviews.view"}))
	both := []uuid.UUID{a.mine, a.theirs}
	seen := 0
	for _, ch := range both {
		id := ch.String()
		got, err := a.q.CompanyReviews(global, &model.CompanyReviewFilter{ChannelID: &id}, nil, nil)
		if err != nil || got.TotalCount != 1 {
			t.Errorf("a global viewer on channel %s lists %d (%v)", id, got.TotalCount, err)
		}
		seen += int(got.TotalCount)
	}
	if seen != 2 {
		t.Errorf("a global viewer saw %d of the 2 reviews", seen)
	}
}

// 6.5, 6.6, 5.1: with the permission on the review's channel an admin decides, answers and changes the aspects
func TestAnAdminModeratesAnswersAndSavesAspects(t *testing.T) {
	a := newCompanyReviewAdmin(t)
	adminID, moderator := a.adminOnMine("reviews.view", "reviews.moderate")
	_, manager := a.adminOnMine("reviews.view", "reviews.manage")

	if _, err := a.m.ReplyToCompanyReview(moderator, a.mineReview.String(), "Thanks"); apperr.CodeOf(err) != "COMPANY_REVIEW_NOT_APPROVED" {
		t.Errorf("answering a pending review: err = %v, want COMPANY_REVIEW_NOT_APPROVED", err)
	}
	approved, err := a.m.ApproveCompanyReview(moderator, a.mineReview.String(), crStr(" Checked "))
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != model.CompanyReviewStatusApproved || approved.ModeratedBy == nil || *approved.ModeratedBy != adminID.String() || approved.ModeratedByIntegration != nil || approved.ModeratedAt == nil || approved.ModerationNote != "Checked" {
		t.Errorf("approved = %+v, want it approved by the admin with the note", approved)
	}
	answered, err := a.m.ReplyToCompanyReview(moderator, a.mineReview.String(), "Thank you")
	if err != nil || answered.Reply == nil || *answered.Reply != "Thank you" || answered.RepliedBy == nil || *answered.RepliedBy != adminID.String() || answered.RepliedAt == nil {
		t.Errorf("answered = %+v, %v", answered, err)
	}
	if cleared, err := a.m.ReplyToCompanyReview(moderator, a.mineReview.String(), "  "); err != nil || cleared.Reply != nil || cleared.RepliedBy != nil {
		t.Errorf("a blank answer left %+v, %v", cleared, err)
	}
	rejected, err := a.m.RejectCompanyReview(moderator, a.mineReview.String(), nil)
	if err != nil || rejected.Status != model.CompanyReviewStatusRejected || rejected.ModerationNote != "" || len(rejected.AspectRatings) != 1 {
		t.Errorf("rejected = %+v, %v", rejected, err)
	}

	// Aspects: the whole set at once, for this channel
	saved, err := a.m.SaveCompanyReviewAspects(manager, a.mine.String(), []*model.CompanyReviewAspectInput{
		{ID: crStr(a.aspect.String()), Labels: []*model.CompanyReviewAspectLabelInput{{Locale: "en", Label: "Shipping"}}, IsRequired: true, Retired: true},
		{Labels: []*model.CompanyReviewAspectLabelInput{{Locale: "EN", Label: "Packaging"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 2 || saved[0].ID != a.aspect.String() || saved[0].Label != "Shipping" || !saved[0].IsRequired || saved[0].RetiredAt == nil || saved[0].RatingCount != 1 ||
		saved[1].Label != "Packaging" || saved[1].RetiredAt != nil || saved[1].SortOrder != 1 || saved[1].ChannelID != a.mine.String() {
		t.Errorf("saved aspects = %+v, %+v", saved[0], saved[1])
	}
	for what, tc := range map[string]struct {
		set  []*model.CompanyReviewAspectInput
		code string
	}{
		"leaving out a rated aspect":      {[]*model.CompanyReviewAspectInput{}, "COMPANY_REVIEW_ASPECT_IN_USE"},
		"an aspect with no default label": {[]*model.CompanyReviewAspectInput{{ID: crStr(a.aspect.String()), Labels: []*model.CompanyReviewAspectLabelInput{{Locale: "de", Label: "Lieferung"}}}}, "COMPANY_REVIEW_ASPECT_LABEL_REQUIRED"},
		"an id that is another channel's": {[]*model.CompanyReviewAspectInput{{ID: crStr(a.aspect.String()), Labels: []*model.CompanyReviewAspectLabelInput{{Locale: "en", Label: "Shipping"}}, Retired: true}, {ID: crStr(uuid.NewString()), Labels: []*model.CompanyReviewAspectLabelInput{{Locale: "en", Label: "X"}}}}, "COMPANY_REVIEW_UNKNOWN_ASPECT"},
		"an id that isn't one":            {[]*model.CompanyReviewAspectInput{{ID: crStr("delivery"), Labels: []*model.CompanyReviewAspectLabelInput{{Locale: "en", Label: "X"}}}}, "COMPANY_REVIEW_UNKNOWN_ASPECT"},
	} {
		if _, err := a.m.SaveCompanyReviewAspects(manager, a.mine.String(), tc.set); apperr.CodeOf(err) != tc.code {
			t.Errorf("%s: err = %v (%s), want %s", what, err, apperr.CodeOf(err), tc.code)
		}
	}
	if n := len(a.mustAspects(a.mine)); n != 2 {
		t.Errorf("after the refused saves the channel has %d aspects, want the 2 saved", n)
	}
}

// 6.9: an integration's token with the same permissions is treated as an admin, and recorded as who acted
func TestAnIntegrationTokenModeratesLikeAnAdmin(t *testing.T) {
	a := newCompanyReviewAdmin(t)
	tokenID, token := a.tokenOnMine("reviews.view", "reviews.moderate")

	page, err := a.q.CompanyReviews(token, nil, nil, nil)
	if err != nil || page.TotalCount != 1 || page.Items[0].ID != a.mineReview.String() {
		t.Fatalf("a token's list = %+v, %v - want my channel's review", page, err)
	}
	approved, err := a.m.ApproveCompanyReview(token, a.mineReview.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if approved.Status != model.CompanyReviewStatusApproved || approved.ModeratedBy != nil || approved.ModeratedByIntegration == nil || *approved.ModeratedByIntegration != tokenID.String() {
		t.Errorf("approved by a token = %+v, want the integration recorded", approved)
	}
	answered, err := a.m.ReplyToCompanyReview(token, a.mineReview.String(), "Refund sent")
	if err != nil || answered.RepliedBy != nil || answered.RepliedByIntegration == nil || *answered.RepliedByIntegration != tokenID.String() {
		t.Errorf("answered by a token = %+v, %v", answered, err)
	}

	// Its grants hold on its channel only, and it holds no more than it was given
	for op, err := range a.operations(token, a.theirsReview, a.theirs) {
		if !errors.Is(err, auth.ErrForbidden) {
			t.Errorf("a token pinned to my channel calling %s on another: err = %v, want ErrForbidden", op, err)
		}
	}
	if _, err := a.m.SaveCompanyReviewAspects(token, a.mine.String(), []*model.CompanyReviewAspectInput{}); !errors.Is(err, auth.ErrForbidden) {
		t.Errorf("a token without reviews.manage saving aspects: err = %v, want ErrForbidden", err)
	}
	if got := a.status(a.theirsReview); got != "pending" {
		t.Errorf("the other channel's review stands %s after the token's calls", got)
	}
}
