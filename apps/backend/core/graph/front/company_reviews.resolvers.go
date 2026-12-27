package front

import (
	"context"

	"github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	"github.com/skeletg/skelet/apps/backend/core/internal/customer"
)

// The one write: a first review and a change to one alike. Who may write, and what a valid review is, are the
// service's - this settles the channel, who is asking and which page they are on
func (r *mutationResolver) SubmitCompanyReview(ctx context.Context, input model.SubmitCompanyReviewInput) (*model.MyCompanyReview, error) {
	if err := r.checkRate(ctx, "company_review_submit"); err != nil {
		return nil, err
	}
	channelID := channelIDFromContext(ctx)
	if channelID == nil {
		return nil, storeRequired()
	}
	author := companyReviewAuthor(ctx, input.GuestEmail)
	// Order ids count up in time and an address is guessable, so the pair is paced by address the way trackOrder is -
	// an IP-rotating guesser gets no more tries at one address than a person would need
	if author.CustomerID == nil && author.GuestEmail != "" {
		if err := r.checkAuthRateKey(ctx, "company_review_guest_email", customer.NormalizeEmail(author.GuestEmail)); err != nil {
			return nil, err
		}
	}
	orderID, err := parseUUIDOpt(input.OrderID)
	if err != nil {
		// An id that isn't one names no order, and is answered as any other order that isn't the caller's
		return nil, companyreview.ErrOrderNotEligible
	}
	ratings, err := companyReviewAspectRatings(input.AspectRatings)
	if err != nil {
		return nil, err
	}
	locale := r.CompanyReviewSvc.PageLocale(ctx, *channelID, orZero(input.Locale), r.activeLocale(ctx))
	rev, err := r.CompanyReviewSvc.Submit(ctx, *channelID, author, companyreview.SubmitInput{
		OrderID:       orderID,
		Rating:        int(input.Rating),
		Comment:       orZero(input.Comment),
		AspectRatings: ratings,
		Locale:        locale,
	})
	if err != nil {
		return nil, err
	}
	asked, err := r.CompanyReviewSvc.ActiveAspects(ctx, *channelID)
	if err != nil {
		return nil, err
	}
	return myCompanyReviewModel(rev, true, companyReviewAspects(ctx, asked, locale)), nil
}

func (r *queryResolver) CompanyReviewSummary(ctx context.Context) (*model.CompanyReviewSummary, error) {
	channelID := channelIDFromContext(ctx)
	if channelID == nil {
		return nil, storeRequired()
	}
	sum, err := r.CompanyReviewSvc.Summary(ctx, *channelID)
	if err != nil {
		return nil, err
	}
	return companyReviewSummaryModel(ctx, sum, r.activeLocale(ctx)), nil
}

func (r *queryResolver) CompanyReviews(ctx context.Context, limit *int32, offset *int32) (*model.CompanyReviewPage, error) {
	channelID := channelIDFromContext(ctx)
	if channelID == nil {
		return nil, storeRequired()
	}
	items, total, err := r.CompanyReviewSvc.PublicList(ctx, *channelID, int(orZero(limit)), int(orZero(offset)))
	if err != nil {
		return nil, err
	}
	out := &model.CompanyReviewPage{Items: make([]*model.PublicCompanyReview, 0, len(items)), Total: int32(total)} //nolint:gosec // a count of rows
	if len(items) == 0 {
		return out, nil
	}
	asked, err := r.CompanyReviewSvc.ActiveAspects(ctx, *channelID)
	if err != nil {
		return nil, err
	}
	aspects := companyReviewAspects(ctx, asked, r.activeLocale(ctx))
	for _, rev := range items {
		out.Items = append(out.Items, publicCompanyReviewModel(rev, aspects))
	}
	return out, nil
}

// Answers for the caller alone, so it is never cached: whether they may write, why not, and their own review
func (r *queryResolver) CompanyReviewForm(ctx context.Context, orderID *string, guestEmail *string, locale *string) (*model.CompanyReviewForm, error) {
	channelID := channelIDFromContext(ctx)
	if channelID == nil {
		return nil, storeRequired()
	}
	author := companyReviewAuthor(ctx, guestEmail)
	if author.CustomerID == nil && author.GuestEmail != "" {
		if err := r.checkAuthRateKey(ctx, "company_review_guest_email", customer.NormalizeEmail(author.GuestEmail)); err != nil {
			return nil, err
		}
	}
	order, err := parseUUIDOpt(orderID)
	if err != nil {
		// Not an id, so not an order: the form answers as it does for no order, which under the order subject is a refusal
		order = nil
	}
	form, err := r.CompanyReviewSvc.Form(ctx, *channelID, author, order)
	if err != nil {
		return nil, err
	}
	pageLocale := r.CompanyReviewSvc.PageLocale(ctx, *channelID, orZero(locale), r.activeLocale(ctx))
	return companyReviewFormModel(form, companyReviewAspects(ctx, form.Aspects, pageLocale)), nil
}
