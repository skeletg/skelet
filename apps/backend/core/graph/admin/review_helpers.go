package admin

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/ai"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/locale"
	"github.com/skeletg/skelet/apps/backend/core/internal/review"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// Returns the fully hydrated review so the dashboard can re-render the row without a follow-up query
func (r *mutationResolver) setReviewStatus(ctx context.Context, id string, status review.Status, note *string) (*model.Review, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return nil, errInvalidID("review id", nil)
	}
	by, err := auth.RequireActor(ctx)
	if err != nil {
		return nil, err
	}
	noteStr := ""
	if note != nil {
		noteStr = *note
	}
	switch status {
	case review.StatusApproved:
		if _, err := r.ReviewSvc.ApproveReview(ctx, uid, by, noteStr); err != nil {
			return nil, err
		}
	case review.StatusRejected:
		if _, err := r.ReviewSvc.RejectReview(ctx, uid, by, noteStr); err != nil {
			return nil, err
		}
	default:
		return nil, apperr.Invalidf("unsupported moderation status %q", status)
	}
	full, err := r.ReviewSvc.GetReviewForModeration(ctx, uid)
	if err != nil {
		return nil, err
	}
	return r.hydrateReviewModel(ctx, full)
}

// Pulls each referenced question with its localized content attached, so answers carry the right label without a per-row N+1 out of the resolver
func (r *Resolver) hydrateReviewModel(ctx context.Context, rev review.Review) (*model.Review, error) {
	locale := r.activeLocale(ctx)
	byID := map[uuid.UUID]*model.ReviewQuestion{}
	for _, a := range rev.Answers {
		if _, ok := byID[a.QuestionID]; ok {
			continue
		}
		q, err := r.ReviewSvc.GetQuestion(ctx, a.QuestionID)
		if err != nil {
			continue
		}
		byID[a.QuestionID] = reviewQuestionToModel(q, locale)
	}
	return reviewToModel(rev, r.MediaLibrarySvc.PublicURL, byID), nil
}

func reviewCategoryToModel(c review.Category) *model.ReviewCategory {
	return &model.ReviewCategory{
		ID:          c.ID.String(),
		Slug:        c.Slug,
		Name:        c.Name,
		Description: c.Description,
		IsActive:    c.IsActive,
		SortOrder:   c.SortOrder,
		CreatedAt:   c.CreatedAt,
		UpdatedAt:   c.UpdatedAt,
	}
}

func reviewModerationTagToModel(t review.ModerationTag) *model.ReviewModerationTag {
	return &model.ReviewModerationTag{
		ID:          t.ID.String(),
		Slug:        t.Slug,
		Name:        t.Name,
		Description: t.Description,
		IsActive:    t.IsActive,
		SortOrder:   t.SortOrder,
		CreatedAt:   t.CreatedAt,
		UpdatedAt:   t.UpdatedAt,
	}
}

func reviewInsightsToModel(in review.Insights) *model.ReviewInsights {
	out := &model.ReviewInsights{
		Total:      int32(in.Total),
		PrevTotal:  int32(in.PrevTotal),
		ByCategory: make([]*model.ReviewCategoryStat, 0, len(in.ByCategory)),
		Timeseries: make([]*model.ReviewInsightPoint, 0, len(in.Timeseries)),
		Volume:     make([]*model.ReviewVolumePoint, 0, len(in.Volume)),
		ByStatus:   make([]*model.ReviewStatusStat, 0, len(in.ByStatus)),
		ByTag:      make([]*model.ReviewTagStat, 0, len(in.ByTag)),
	}
	for _, s := range in.ByStatus {
		out.ByStatus = append(out.ByStatus, &model.ReviewStatusStat{
			Status: reviewStatusToModel(review.Status(s.Status)),
			Count:  int32(s.Count),
		})
	}
	for _, t := range in.ByTag {
		out.ByTag = append(out.ByTag, &model.ReviewTagStat{
			Slug:      t.Slug,
			Name:      t.Name,
			Count:     int32(t.Count),
			PrevCount: int32(t.PrevCount),
		})
	}
	for _, s := range in.ByCategory {
		out.ByCategory = append(out.ByCategory, &model.ReviewCategoryStat{
			Slug:      s.Slug,
			Name:      s.Name,
			Count:     int32(s.Count),
			PrevCount: int32(s.PrevCount),
		})
	}
	for _, p := range in.Timeseries {
		out.Timeseries = append(out.Timeseries, &model.ReviewInsightPoint{Period: p.Period, Slug: p.Slug, Count: int32(p.Count)})
	}
	for _, v := range in.Volume {
		out.Volume = append(out.Volume, &model.ReviewVolumePoint{Period: v.Period, Count: int32(v.Count)})
	}
	return out
}

// AllContent is always taken from q.AllContent - preloading that slice is the resolver's job when it cares
func reviewQuestionToModel(q review.Question, locale string) *model.ReviewQuestion {
	out := &model.ReviewQuestion{
		ID:           q.ID.String(),
		Slug:         q.Slug,
		InputType:    reviewInputTypeToModel(q.InputType),
		IsRequired:   q.IsRequired,
		AllowComment: q.AllowComment,
		SortOrder:    q.SortOrder,
		CreatedAt:    q.CreatedAt,
		UpdatedAt:    q.UpdatedAt,
	}
	if len(q.AllContent) > 0 { // AllContent first - the per-locale list editor relies on it
		out.AllContent = make([]*model.ReviewQuestionContent, len(q.AllContent))
		for i, c := range q.AllContent {
			cc := c
			out.AllContent[i] = reviewQuestionContentToModel(cc)
		}
	}
	// Content wants an exact locale hit, then the locale's language ("de" for "de-at"), then the first AllContent entry, then a slug-labeled stub so admin readers never meet a nil pointer
	want := []string{strings.ToLower(strings.TrimSpace(locale))}
	if language, _, regional := strings.Cut(want[0], "-"); regional {
		want = append(want, language)
	}
	for _, code := range want {
		for i := range q.AllContent {
			if out.Content == nil && strings.EqualFold(q.AllContent[i].Locale, code) {
				out.Content = reviewQuestionContentToModel(q.AllContent[i])
			}
		}
	}
	if out.Content == nil && len(q.AllContent) > 0 {
		out.Content = reviewQuestionContentToModel(q.AllContent[0])
	}
	if out.Content == nil {
		out.Content = &model.ReviewQuestionContent{
			Locale: locale,
			Label:  q.Slug,
		}
	}
	return out
}

func reviewQuestionContentToModel(c review.QuestionContent) *model.ReviewQuestionContent {
	return &model.ReviewQuestionContent{
		Locale:    c.Locale,
		Label:     c.Label,
		HelpText:  c.HelpText,
		UpdatedAt: c.UpdatedAt,
	}
}

func reviewInputTypeToModel(t review.InputType) model.ReviewQuestionInputType {
	switch t {
	case review.InputTypeRating1To5:
		return model.ReviewQuestionInputTypeRating1_5
	case review.InputTypeYesNo:
		return model.ReviewQuestionInputTypeYesNo
	case review.InputTypeFreeText:
		return model.ReviewQuestionInputTypeFreeText
	}
	return model.ReviewQuestionInputTypeRating1_5
}

func modelToReviewInputType(t model.ReviewQuestionInputType) review.InputType {
	switch t {
	case model.ReviewQuestionInputTypeRating1_5:
		return review.InputTypeRating1To5
	case model.ReviewQuestionInputTypeYesNo:
		return review.InputTypeYesNo
	case model.ReviewQuestionInputTypeFreeText:
		return review.InputTypeFreeText
	}
	return review.InputTypeRating1To5
}

func reviewStatusToModel(s review.Status) model.ReviewStatus {
	switch s {
	case review.StatusPending:
		return model.ReviewStatusPending
	case review.StatusApproved:
		return model.ReviewStatusApproved
	case review.StatusRejected:
		return model.ReviewStatusRejected
	}
	return model.ReviewStatusPending
}

func modelToReviewStatus(s model.ReviewStatus) review.Status {
	switch s {
	case model.ReviewStatusPending:
		return review.StatusPending
	case model.ReviewStatusApproved:
		return review.StatusApproved
	case model.ReviewStatusRejected:
		return review.StatusRejected
	}
	return review.StatusPending
}

func reviewToModel(
	r review.Review,
	publicURL func(string) string, // pass medialibrary's PublicURL bound method - it turns an object key into a renderable URL
	questionByID map[uuid.UUID]*model.ReviewQuestion, // built by the caller, usually from one ListAssignedQuestions call, so answers carry the full localized question
) *model.Review {
	out := &model.Review{
		ID:                 r.ID.String(),
		ProductID:          r.ProductID.String(),
		GuestName:          r.GuestName,
		GuestEmail:         r.GuestEmail,
		ChannelID:          r.ChannelID.String(),
		Locale:             r.Locale,
		Title:              r.Title,
		Body:               r.Body,
		IsVerifiedPurchase: r.IsVerifiedPurchase,
		Status:             reviewStatusToModel(r.Status),
		SubmittedAt:        r.SubmittedAt,
		ModeratorNote:      r.ModeratorNote,
		ModerationLabel:    r.ModerationLabel,
		ModerationReason:   r.ModerationReason,
		MerchantReply:      r.MerchantReply,
	}
	if r.CustomerID != nil {
		s := r.CustomerID.String()
		out.CustomerID = &s
	}
	out.CategorySlugs = r.CategorySlugs // [String!]! is non-null, so these emit an empty array, never null
	if out.CategorySlugs == nil {
		out.CategorySlugs = []string{}
	}
	out.ModerationTags = r.ModerationTags
	if out.ModerationTags == nil {
		out.ModerationTags = []string{}
	}
	if r.MerchantReplyAt != nil {
		t := *r.MerchantReplyAt
		out.MerchantReplyAt = &t
	}
	if r.ModeratedAt != nil {
		t := *r.ModeratedAt
		out.ModeratedAt = &t
	}
	if r.ModeratedBy != nil {
		id := r.ModeratedBy.String()
		out.ModeratedBy = &id
	}
	if r.ModeratedByIntegration != nil {
		id := r.ModeratedByIntegration.String()
		out.ModeratedByIntegration = &id
	}
	out.Answers = make([]*model.ReviewAnswer, 0, len(r.Answers))
	for _, a := range r.Answers {
		ans := &model.ReviewAnswer{
			Text: a.TextValue,
		}
		if q := questionByID[a.QuestionID]; q != nil {
			ans.Question = q
		} else {
			ans.Question = &model.ReviewQuestion{ID: a.QuestionID.String()} // not in the hydration map, so a stub keeps the response's identity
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
	out.Media = make([]*model.ReviewMedia, 0, len(r.Media))
	for _, m := range r.Media {
		mm := &model.ReviewMedia{
			ID:        m.ID.String(),
			AssetID:   m.AssetID.String(),
			Private:   m.Private,
			MimeType:  m.MimeType,
			SizeBytes: int32(m.SizeBytes),
		}
		// A file out of public reach has no address: it is read through the review media route, which asks who is reading
		if !m.Private {
			mm.URL = publicURL(m.ObjectKey)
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

// Feeds the AI reply-drafter the review's sentiment - 0 when the review carries no rating answers
func avgReviewRating(rev review.Review) int {
	sum, n := 0, 0
	for _, a := range rev.Answers {
		if a.RatingValue != nil {
			sum += int(*a.RatingValue)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return (sum + n/2) / n
}

// The channel scope can't be inferred from a review id, so the lookup lives here rather than in every mutation
func (r *mutationResolver) requireReviewModerate(ctx context.Context, id string) error {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "reviews.moderate"); err != nil {
		return err
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return errInvalidID("review id", nil)
	}
	rev, err := r.ReviewSvc.GetReviewForModeration(ctx, uid)
	if err != nil {
		return errNotFound("review")
	}
	return auth.RequireChannelPermission(ctx, r.AdminSvc, "reviews.moderate", rev.ChannelID, nil)
}

// Summaries are per channel and per language, so this regenerates every language's for each channel the admin moderates
// The text handed back is the selected channel's, or the first channel's when none is selected, in the request's language or else that channel's default
func (r *mutationResolver) generateReviewSummaries(ctx context.Context, productID uuid.UUID) (string, error) {
	permitted, err := auth.LoadPermittedChannels(ctx, r.AdminSvc, "reviews.moderate")
	if err != nil {
		return "", err
	}
	channels, err := r.ReviewSvc.ReviewChannels(ctx, productID)
	if err != nil {
		return "", err
	}
	shown := uuid.Nil
	if sv, ok := channel.FromContext(ctx); ok && sv != nil {
		shown = sv.ID
	}
	for _, ch := range channels {
		if !permitted.Allows(ch) {
			continue
		}
		if _, err := r.ReviewSvc.GenerateProductSummaries(ctx, productID, ch); err != nil {
			return "", err
		}
		if shown == uuid.Nil {
			shown = ch
		}
	}
	if shown == uuid.Nil || !permitted.Allows(shown) {
		return "", nil
	}
	sv, err := r.ChannelSvc.GetByID(ctx, shown)
	if err != nil {
		return "", nil
	}
	onChannel := channel.WithChannel(ctx, &sv)
	for _, lang := range []string{locale.FromContext(ctx), sv.DefaultLocale} {
		if sum, err := r.ReviewSvc.GetProductSummary(onChannel, productID, lang); err == nil && sum != "" {
			return sum, nil
		}
	}
	return "", nil
}

// The channels a review list or tally covers: the one asked for, else the dashboard's selected one, else every channel the caller reads reviews in - nil for all of them, none when they read them nowhere
func (r *queryResolver) reviewChannelScope(ctx context.Context, channelID *string) (channels []uuid.UUID, none bool, err error) {
	return r.readableChannels(ctx, "reviews.view", channelID)
}

// What the reply drafter is told about a review - its product by name, in the review's language where the product has one
func (r *mutationResolver) reviewReplyInput(ctx context.Context, rev review.Review) ai.ReviewReplyInput {
	in := ai.ReviewReplyInput{
		Locale: rev.Locale,
		Title:  rev.Title,
		Body:   review.ReviewBodyText(rev),
		Rating: avgReviewRating(rev),
	}
	if r.CatalogSvc != nil {
		if content, err := r.CatalogSvc.LoadProductsContent(ctx, []uuid.UUID{rev.ProductID}, rev.Locale); err == nil {
			in.ProductName = content[rev.ProductID].Name
		}
	}
	return in
}
