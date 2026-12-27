package admin

import (
	"context"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

func (r *mutationResolver) ApproveCompanyReview(ctx context.Context, id string, note *string) (*model.CompanyReview, error) {
	reviewID, by, err := r.requireCompanyReviewModerate(ctx, id)
	if err != nil {
		return nil, err
	}
	rev, err := r.CompanyReviewSvc.Approve(ctx, reviewID, by, deref(note))
	if err != nil {
		return nil, err
	}
	return r.companyReviewModel(ctx, rev)
}

func (r *mutationResolver) RejectCompanyReview(ctx context.Context, id string, note *string) (*model.CompanyReview, error) {
	reviewID, by, err := r.requireCompanyReviewModerate(ctx, id)
	if err != nil {
		return nil, err
	}
	rev, err := r.CompanyReviewSvc.Reject(ctx, reviewID, by, deref(note))
	if err != nil {
		return nil, err
	}
	return r.companyReviewModel(ctx, rev)
}

// The answer is public, so it takes the same permission as publishing the review does
func (r *mutationResolver) ReplyToCompanyReview(ctx context.Context, id string, reply string) (*model.CompanyReview, error) {
	reviewID, by, err := r.requireCompanyReviewModerate(ctx, id)
	if err != nil {
		return nil, err
	}
	rev, err := r.CompanyReviewSvc.Reply(ctx, reviewID, by, reply)
	if err != nil {
		return nil, err
	}
	return r.companyReviewModel(ctx, rev)
}

// Aspects are a channel's own, so the grant has to hold on that channel - one held somewhere else changes nothing here
func (r *mutationResolver) SaveCompanyReviewAspects(ctx context.Context, channelID string, aspects []*model.CompanyReviewAspectInput) ([]*model.CompanyReviewAspect, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "reviews.manage"); err != nil {
		return nil, err
	}
	ch, err := parseID(channelID, "channel")
	if err != nil {
		return nil, err
	}
	if err := auth.RequireChannelPermission(ctx, r.AdminSvc, "reviews.manage", ch, nil); err != nil {
		return nil, err
	}
	set, err := companyReviewAspectInputs(aspects)
	if err != nil {
		return nil, err
	}
	saved, err := r.CompanyReviewSvc.SaveAspects(ctx, ch, set)
	if err != nil {
		return nil, err
	}
	return r.companyReviewAspectLabeller(ctx).aspects(ctx, ch, saved).ordered, nil
}

// The channels are the caller's: the one asked for, else the dashboard's selected one, else every channel they read
// reviews in. The tiles are counted over the same channels and the same rating and locale as the list
func (r *queryResolver) CompanyReviews(ctx context.Context, filter *model.CompanyReviewFilter, limit *int32, offset *int32) (*model.CompanyReviewListPage, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "reviews.view"); err != nil {
		return nil, err
	}
	var channelArg *string
	if filter != nil {
		channelArg = filter.ChannelID
	}
	channels, none, err := r.reviewChannelScope(ctx, channelArg)
	if err != nil {
		return nil, err
	}
	page := &model.CompanyReviewListPage{Items: []*model.CompanyReview{}, Counts: &model.CompanyReviewCounts{}}
	if none {
		return page, nil
	}
	f := companyReviewListFilter(filter, channels)
	items, total, err := r.CompanyReviewSvc.List(ctx, f, int(derefInt32Default(limit, 0)), int(derefInt32Default(offset, 0)))
	if err != nil {
		return nil, err
	}
	counts, err := r.CompanyReviewSvc.Counts(ctx, f)
	if err != nil {
		return nil, err
	}
	page.TotalCount = int32(total) //nolint:gosec // a count of rows
	page.Counts = companyReviewCountsModel(counts)
	labeller := r.companyReviewAspectLabeller(ctx)
	for _, rev := range items {
		item, err := labeller.review(ctx, rev)
		if err != nil {
			return nil, err
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}

func (r *queryResolver) CompanyReview(ctx context.Context, id string) (*model.CompanyReview, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "reviews.view"); err != nil {
		return nil, err
	}
	reviewID, err := parseID(id, "company review")
	if err != nil {
		return nil, err
	}
	rev, err := r.CompanyReviewSvc.Get(ctx, reviewID)
	if err != nil {
		return nil, err
	}
	if err := auth.RequireChannelPermission(ctx, r.AdminSvc, "reviews.view", rev.ChannelID, nil); err != nil {
		return nil, err
	}
	return r.companyReviewModel(ctx, rev)
}

func (r *queryResolver) CompanyReviewAspects(ctx context.Context, channelID string) ([]*model.CompanyReviewAspect, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "reviews.view"); err != nil {
		return nil, err
	}
	ch, err := parseID(channelID, "channel")
	if err != nil {
		return nil, err
	}
	if err := auth.RequireChannelPermission(ctx, r.AdminSvc, "reviews.view", ch, nil); err != nil {
		return nil, err
	}
	aspects, err := r.CompanyReviewSvc.Aspects(ctx, ch)
	if err != nil {
		return nil, err
	}
	return r.companyReviewAspectLabeller(ctx).aspects(ctx, ch, aspects).ordered, nil
}
