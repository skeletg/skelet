package front

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"

	model1 "github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/graph/front/dataloaders"
	"github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/customer"
	"github.com/skeletg/skelet/apps/backend/core/internal/medialibrary"
	"github.com/skeletg/skelet/apps/backend/core/internal/review"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

func (r *Resolver) voterFromContext(ctx context.Context) (review.Voter, error) { // just gathers the two policy inputs - auth-context customer and X-Review-Voter-Token - and hands them to review.Service.ResolveVoter, the same implementation the dataloader path in cmd/server/main.go uses
	customerID := channel.OptionalCustomerID(ctx)
	var rawToken string
	if req, ok := auth.RequestFromContext(ctx); ok {
		rawToken = req.Header.Get("X-Review-Voter-Token")
	}
	return r.ReviewSvc.ResolveVoter(ctx, customerID, rawToken, r.VoterTokenSecret)
}

func (r *Resolver) voteCountsFor(ctx context.Context, obj *model1.Review) (*review.VoteCounts, error) { // hits the renderCache primed by Product.reviews, then falls through to a single-row lookup for paths that don't list reviews in batch (post-mutation responses)
	if obj == nil || obj.ID == "" {
		return nil, nil
	}
	rid, err := uuid.Parse(obj.ID)
	if err != nil {
		return nil, nil
	}
	v, err := r.cachedVoteCounts(ctx, rid)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// The questions the rows' answers point at, worded in the request's locale down the usual fallbacks
// With product context the product type's assigned list answers most of them from the per-request cache; whatever it doesn't cover - a question since unassigned, the single review a mutation hands back - is read by id and localized the same way, so a label never falls to a slug just because of the path it came down
func (r *Resolver) buildQuestionLookup(ctx context.Context, prod *model1.Product, rows []review.Review) (map[uuid.UUID]*model1.ReviewQuestion, error) {
	out := map[uuid.UUID]*model1.ReviewQuestion{}
	locale := r.activeLocale(ctx)
	if prod != nil && prod.ProductType != nil {
		if ptID, err := uuid.Parse(prod.ProductType.ID); err == nil {
			if questions, err := r.getAssignedQuestionsLocalized(ctx, ptID, locale); err == nil {
				for _, q := range questions {
					out[q.ID] = reviewQuestionToModel(q)
				}
			}
		}
	}
	var missing []uuid.UUID
	for _, row := range rows {
		for _, a := range row.Answers {
			if _, ok := out[a.QuestionID]; !ok && !slices.Contains(missing, a.QuestionID) {
				missing = append(missing, a.QuestionID)
			}
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	byID, err := r.ReviewSvc.GetQuestionsByIDs(ctx, missing)
	if err != nil {
		return out, nil // the answers keep their id-only stubs rather than failing the page
	}
	questions := make([]review.Question, 0, len(byID))
	for _, q := range byID {
		questions = append(questions, q)
	}
	if questions, err = r.ReviewSvc.LocalizeQuestions(ctx, questions, locale); err != nil {
		return out, nil
	}
	for _, q := range questions {
		out[q.ID] = reviewQuestionToModel(q)
	}
	return out, nil
}

// A mutation's caller has no product model on hand (the row carries product_id only), so the questions are read by id - and one review has no page of votes worth priming, its vote fields look themselves up
func (r *Resolver) hydrateReviewModel(ctx context.Context, rev review.Review) (*model1.Review, error) {
	questionByID, err := r.buildQuestionLookup(ctx, nil, []review.Review{rev})
	if err != nil {
		return nil, err
	}
	return reviewToModel(rev, r.MediaLibrarySvc.PublicURL, questionByID), nil
}

// Maps a page of reviews with their questions resolved once for the page, and primes vote tallies and the caller's own votes in one round-trip so helpfulCount / notHelpfulCount / myVote don't go N+1 across it
func (r *Resolver) reviewModels(ctx context.Context, prod *model1.Product, rows []review.Review) ([]*model1.Review, error) {
	questionByID, err := r.buildQuestionLookup(ctx, prod, rows)
	if err != nil {
		return nil, err
	}
	reviewIDs := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		reviewIDs[i] = row.ID
	}
	if err := r.primeReviewVotes(ctx, reviewIDs); err != nil {
		return nil, err
	}
	out := make([]*model1.Review, len(rows))
	for i, row := range rows {
		out[i] = reviewToModel(row, r.MediaLibrarySvc.PublicURL, questionByID)
	}
	return out, nil
}

// The most reviews one list call returns - a page is a page, and an unbounded limit is a way to make one request read a product's whole history
const maxReviewPage = 50

// The nullable list arguments normalized: the schema's defaults when absent, the page size capped, never a negative offset
func reviewListOptions(limit, offset *int32, sort *model.ReviewSort, withMediaOnly *bool) review.ListOptions {
	opts := review.ListOptions{Limit: 10, Sort: review.SortNewest}
	if limit != nil {
		opts.Limit = min(max(*limit, 1), maxReviewPage)
	}
	if offset != nil {
		opts.Offset = max(*offset, 0)
	}
	if sort != nil {
		switch *sort {
		case model.ReviewSortOldest:
			opts.Sort = review.SortOldest
		case model.ReviewSortHighest:
			opts.Sort = review.SortHighest
		case model.ReviewSortLowest:
			opts.Sort = review.SortLowest
		}
	}
	opts.MediaOnly = withMediaOnly != nil && *withMediaOnly
	return opts
}

// The summary card's numbers with the live vote policy beside them - perQuestion stays empty until a caller that asked for it fills it
func (r *Resolver) aggregatesToModel(ctx context.Context, agg review.Aggregates) *model.ReviewAggregates {
	out := &model.ReviewAggregates{
		Count:        int32(agg.Count),
		Distribution: []int32{int32(agg.Distribution[0]), int32(agg.Distribution[1]), int32(agg.Distribution[2]), int32(agg.Distribution[3]), int32(agg.Distribution[4])},
		PerQuestion:  []*model.ReviewQuestionAverage{},
		VotingPolicy: &model.ReviewVotingPolicy{
			RequireAuthentication: r.ReviewSvc.ReadPolicy(ctx).RequireAuthenticationToVote,
		},
	}
	if agg.OverallAverage != nil {
		v := *agg.OverallAverage
		out.OverallAverage = &v
	}
	return out
}

func perQuestionToModel(perQuestion []review.QuestionAverage, questions []review.Question) []*model.ReviewQuestionAverage {
	byID := make(map[uuid.UUID]review.Question, len(questions))
	for _, q := range questions {
		byID[q.ID] = q
	}
	out := make([]*model.ReviewQuestionAverage, 0, len(perQuestion))
	for _, p := range perQuestion {
		q, ok := byID[p.QuestionID]
		if !ok {
			continue // a question the form no longer asks has no label to show its average under
		}
		out = append(out, &model.ReviewQuestionAverage{
			Question: reviewQuestionToModel(q),
			Average:  p.Average,
			Count:    int32(p.Count),
		})
	}
	return out
}

// One answer, four outcomes - the page shows the Write-a-review CTA, the Sign-in prompt, the Already-reviewed link, or the Buy-it-first nudge off this
func (r *Resolver) reviewEligibility(ctx context.Context, productID uuid.UUID) (*model.ReviewEligibility, error) {
	var customerID uuid.UUID
	if id := channel.OptionalCustomerID(ctx); id != nil {
		customerID = *id
	}
	e, err := r.ReviewSvc.CheckEligibility(ctx, customerID, productID)
	if err != nil {
		return nil, err
	}
	out := &model.ReviewEligibility{CanReview: e.CanReview}
	if e.ExistingReviewID != nil {
		id := e.ExistingReviewID.String()
		out.ExistingReviewID = &id
	}
	switch e.Reason {
	case review.EligibilityNotAuthenticated:
		reason := model.ReviewIneligibilityReasonNotAuthenticated
		out.Reason = &reason
	case review.EligibilityNotPurchased:
		reason := model.ReviewIneligibilityReasonNotPurchased
		out.Reason = &reason
	case review.EligibilityAlreadyReviewed:
		reason := model.ReviewIneligibilityReasonAlreadyReviewed
		out.Reason = &reason
	}
	return out, nil
}

// The signed-in customer's own review of the product - nil when nobody is signed in or they wrote none
func (r *Resolver) ownReview(ctx context.Context, productID uuid.UUID) (*model.OwnReview, error) {
	customerID := channel.OptionalCustomerID(ctx)
	if customerID == nil {
		return nil, nil
	}
	rev, err := r.ReviewSvc.GetCustomerReviewWithDetails(ctx, *customerID, productID)
	if errors.Is(err, review.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m, err := r.hydrateReviewModel(ctx, rev)
	if err != nil {
		return nil, err
	}
	out := &model.OwnReview{Review: m, Status: m.Status, MediaAssetIds: make([]string, len(rev.Media))}
	for i, media := range rev.Media {
		out.MediaAssetIds[i] = media.AssetID.String()
	}
	return out, nil
}

// What a review submission carries besides the product it is about
type reviewSubmission struct {
	Title, Body           *string
	Answers               []*model.ReviewAnswerInput
	MediaAssetIDs         []string
	GuestName, GuestEmail *string
}

// An authenticated caller becomes the author with replace-on-resubmit semantics (UNIQUE partial index); a guest gets GuestName as the visible author, and only when reviews/policy/require_authentication is false on this channel - the service rejects the rest
func (r *Resolver) submitReview(ctx context.Context, channelID, productID, productTypeID uuid.UUID, in reviewSubmission) (*model1.Review, error) {
	customerIDPtr := channel.OptionalCustomerID(ctx)
	answers := make([]review.AnswerInput, 0, len(in.Answers))
	for _, a := range in.Answers {
		if a == nil {
			continue
		}
		qid, err := uuid.Parse(a.QuestionID)
		if err != nil {
			return nil, apperr.New("INVALID_ID", apperr.ClassValidation, fmt.Sprintf("invalid question id %q", a.QuestionID))
		}
		ai := review.AnswerInput{
			QuestionID: qid,
		}
		if a.Rating != nil {
			v := int16(*a.Rating)
			ai.RatingValue = &v
		}
		if a.BoolValue != nil {
			v := *a.BoolValue
			ai.BoolValue = &v
		}
		if a.Text != nil {
			ai.TextValue = *a.Text
		}
		answers = append(answers, ai)
	}
	mediaIDs := make([]uuid.UUID, 0, len(in.MediaAssetIDs))
	for _, idStr := range in.MediaAssetIDs {
		id, err := uuid.Parse(idStr)
		if err != nil {
			return nil, apperr.New("INVALID_ID", apperr.ClassValidation, fmt.Sprintf("invalid media asset id %q", idStr))
		}
		mediaIDs = append(mediaIDs, id)
	}
	for _, id := range mediaIDs { // confirm what the customer just uploaded - skipping a missing asset is fine, the media insert below raises a clearer FK error on a bogus id
		if _, err := r.MediaLibrarySvc.ConfirmUpload(ctx, medialibrary.ConfirmUploadInput{AssetID: id}); err != nil {
			// Already-confirmed and never-pending are expected on resubmit and get swallowed so resubmits don't 500 - a DB/S3 failure is logged instead, since the review still submits best-effort but the failure has to stay visible
			if !errors.Is(err, medialibrary.ErrAssetNotPending) && !errors.Is(err, medialibrary.ErrAssetNotFound) {
				applog.From(ctx).Warn("review: confirm media upload failed", "asset_id", id, "err", err)
			}
		}
	}
	deref := func(s *string) string {
		if s == nil {
			return ""
		}
		return strings.TrimSpace(*s)
	}
	submitInput := review.SubmitReviewInput{
		ProductID:     productID,
		CustomerID:    customerIDPtr,
		ChannelID:     channelID,
		Locale:        r.activeLocale(ctx),
		Title:         deref(in.Title),
		Body:          deref(in.Body),
		Answers:       answers,
		MediaAssetIDs: mediaIDs,
	}
	if customerIDPtr == nil {
		submitInput.GuestName = deref(in.GuestName)
		submitInput.GuestEmail = deref(in.GuestEmail)
	}
	rev, err := r.ReviewSvc.SubmitReview(ctx, productTypeID, submitInput)
	if err != nil {
		return nil, err
	}
	full, err := r.ReviewSvc.GetReviewWithDetails(ctx, rev.ID)
	if err != nil {
		return nil, err
	}
	return r.hydrateReviewModel(ctx, full)
}

// Privacy line: a public review never reveals the reviewer's email or surname, so a customer is "First L." and a guest the name they gave at submission
// "" when there is nothing to show - the storefront words that itself, in the page's language
func (r *Resolver) reviewAuthorName(ctx context.Context, obj *model1.Review) string {
	if obj == nil {
		return ""
	}
	if obj.CustomerID == nil || *obj.CustomerID == "" {
		return strings.TrimSpace(obj.GuestName) // required at submission time, but a hand-inserted row can lack it
	}
	cid, err := uuid.Parse(*obj.CustomerID)
	if err != nil {
		return ""
	}
	c, err := r.loadCustomer(ctx, cid) // every author name in the request feeds the loader, which fires ONE batched SELECT for all distinct ids on the next tick
	if err != nil {
		return "" // a missing customer row shouldn't take down the review list
	}
	first := strings.TrimSpace(c.FirstName)
	last := strings.TrimSpace(c.LastName)
	if first != "" && last != "" {
		return first + " " + string([]rune(last)[0]) + "."
	}
	if first != "" {
		return first
	}
	if last != "" { // a surname alone is still only shown as its initial
		return string([]rune(last)[0]) + "."
	}
	return ""
}

// Content must already be hydrated for the active locale; the front Label/HelpText resolvers read the Content slice, so both Content and AllContent get the same single row and either path works
func reviewQuestionToModel(q review.Question) *model1.ReviewQuestion {
	out := &model1.ReviewQuestion{
		ID:           q.ID.String(),
		Slug:         q.Slug,
		InputType:    inputTypeToModel(q.InputType),
		IsRequired:   q.IsRequired,
		AllowComment: q.AllowComment,
		SortOrder:    q.SortOrder,
		CreatedAt:    q.CreatedAt,
		UpdatedAt:    q.UpdatedAt,
	}
	if q.Content != nil {
		c := *q.Content
		out.Content = &model1.ReviewQuestionContent{
			Locale:    c.Locale,
			Label:     c.Label,
			HelpText:  c.HelpText,
			UpdatedAt: c.UpdatedAt,
		}
		out.AllContent = []*model1.ReviewQuestionContent{out.Content}
	}
	return out
}

func inputTypeToModel(t review.InputType) model1.ReviewQuestionInputType {
	switch t {
	case review.InputTypeRating1To5:
		return model1.ReviewQuestionInputTypeRating1_5
	case review.InputTypeYesNo:
		return model1.ReviewQuestionInputTypeYesNo
	case review.InputTypeFreeText:
		return model1.ReviewQuestionInputTypeFreeText
	}
	return model1.ReviewQuestionInputTypeRating1_5
}

// The PDP never shows the moderator note or id, but the autobound admin/model.Review carries them - setting them anyway is safe because gqlgen projects only what the schema declares
func reviewToModel(
	r review.Review,
	publicURL func(string) string,
	questionByID map[uuid.UUID]*model1.ReviewQuestion,
) *model1.Review {
	out := &model1.Review{
		ID:                 r.ID.String(),
		ProductID:          r.ProductID.String(),
		GuestName:          r.GuestName,
		GuestEmail:         r.GuestEmail,
		ChannelID:          r.ChannelID.String(),
		Locale:             r.Locale,
		Title:              r.Title,
		Body:               r.Body,
		IsVerifiedPurchase: r.IsVerifiedPurchase,
		SubmittedAt:        r.SubmittedAt,
		ModeratorNote:      r.ModeratorNote,
		MerchantReply:      r.MerchantReply,
	}
	if r.CustomerID != nil {
		s := r.CustomerID.String()
		out.CustomerID = &s
	}
	if r.MerchantReplyAt != nil {
		t := *r.MerchantReplyAt
		out.MerchantReplyAt = &t
	}
	switch r.Status { // status is admin-only in spirit, but the autobound struct demands a value - unset rows fall to PENDING
	case review.StatusApproved:
		out.Status = model1.ReviewStatusApproved
	case review.StatusRejected:
		out.Status = model1.ReviewStatusRejected
	default:
		out.Status = model1.ReviewStatusPending
	}
	out.Answers = make([]*model1.ReviewAnswer, 0, len(r.Answers))
	for _, a := range r.Answers {
		ans := &model1.ReviewAnswer{Text: a.TextValue}
		if q, ok := questionByID[a.QuestionID]; ok {
			ans.Question = q
		} else {
			ans.Question = &model1.ReviewQuestion{ID: a.QuestionID.String()}
		}
		if a.RatingValue != nil {
			r32 := int32(*a.RatingValue)
			ans.Rating = &r32
		}
		if a.BoolValue != nil {
			b := *a.BoolValue
			ans.BoolValue = &b
		}
		out.Answers = append(out.Answers, ans)
	}
	out.Media = make([]*model1.ReviewMedia, 0, len(r.Media))
	for _, m := range r.Media {
		mm := &model1.ReviewMedia{
			ID:        m.ID.String(),
			URL:       publicURL(m.ObjectKey),
			MimeType:  m.MimeType,
			SizeBytes: int32(m.SizeBytes),
		}
		if m.Width != nil {
			v := *m.Width
			mm.Width = &v
		}
		if m.Height != nil {
			v := *m.Height
			mm.Height = &v
		}
		out.Media = append(out.Media, mm)
	}
	return out
}

func computeOverallRating(answers []*model1.ReviewAnswer) *float64 {
	count := 0
	sum := 0.0
	for _, a := range answers {
		if a == nil || a.Rating == nil {
			continue
		}
		sum += float64(*a.Rating)
		count++
	}
	if count == 0 {
		return nil
	}
	avg := sum / float64(count)
	return &avg
}

func productIDFromObj(obj *model1.Product) (uuid.UUID, error) { // fails fast on a malformed UUID rather than carrying it down through the layers
	if obj == nil || obj.ID == "" {
		return uuid.Nil, fmt.Errorf("product context missing")
	}
	return uuid.Parse(obj.ID)
}

// The DataLoader batches N concurrent calls into one query when the middleware is mounted, and the single-row fallback keeps tests and CLI paths that skip the HTTP chain working
func (r *Resolver) loadCustomer(ctx context.Context, id uuid.UUID) (customer.Customer, error) {
	if loaders := dataloaders.For(ctx); loaders != nil {
		return loaders.Customer.Load(ctx, id)()
	}
	return r.CustomerSvc.GetByID(ctx, id)
}

func selectsField(ctx context.Context, name string) bool {
	return slices.Contains(graphql.CollectAllFields(ctx), name)
}
