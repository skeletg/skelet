package admin

import (
	"context"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// The channel can't be read off a review's id, so the lookup lives here rather than in each mutation: the permission
// anywhere first, so a caller without it learns nothing about which ids exist, then on the review's own channel.
// It hands back who is acting, an admin or an integration's token alike
func (r *mutationResolver) requireCompanyReviewModerate(ctx context.Context, id string) (uuid.UUID, auth.Actor, error) {
	if err := auth.RequirePermission(ctx, r.AdminSvc, "reviews.moderate"); err != nil {
		return uuid.Nil, auth.Actor{}, err
	}
	reviewID, err := parseID(id, "company review")
	if err != nil {
		return uuid.Nil, auth.Actor{}, err
	}
	rev, err := r.CompanyReviewSvc.Get(ctx, reviewID)
	if err != nil {
		return uuid.Nil, auth.Actor{}, err
	}
	if err := auth.RequireChannelPermission(ctx, r.AdminSvc, "reviews.moderate", rev.ChannelID, nil); err != nil {
		return uuid.Nil, auth.Actor{}, err
	}
	by, err := auth.RequireActor(ctx)
	if err != nil {
		return uuid.Nil, auth.Actor{}, err
	}
	return reviewID, by, nil
}

func (r *Resolver) companyReviewModel(ctx context.Context, rev companyreview.Review) (*model.CompanyReview, error) {
	return r.companyReviewAspectLabeller(ctx).review(ctx, rev)
}

// A channel's aspects as the dashboard shows them, by id and in form order
type companyReviewChannelAspects struct {
	ordered []*model.CompanyReviewAspect
	byID    map[uuid.UUID]*model.CompanyReviewAspect
}

// Labels aspects in the request's locale, reading each channel's aspects and default locale once however many of
// its reviews a list holds
type companyReviewAspectLabeller struct {
	svc       *companyreview.Service
	locale    string
	byChannel map[uuid.UUID]companyReviewChannelAspects
}

func (r *Resolver) companyReviewAspectLabeller(ctx context.Context) *companyReviewAspectLabeller {
	return &companyReviewAspectLabeller{svc: r.CompanyReviewSvc, locale: r.activeLocale(ctx), byChannel: map[uuid.UUID]companyReviewChannelAspects{}}
}

// aspects turns a channel's aspects, already read, into what the dashboard is handed
func (l *companyReviewAspectLabeller) aspects(ctx context.Context, channelID uuid.UUID, aspects []companyreview.Aspect) companyReviewChannelAspects {
	defaultLocale := l.svc.DefaultLocale(ctx, channelID)
	set := companyReviewChannelAspects{
		ordered: make([]*model.CompanyReviewAspect, 0, len(aspects)),
		byID:    make(map[uuid.UUID]*model.CompanyReviewAspect, len(aspects)),
	}
	for _, a := range aspects {
		m := &model.CompanyReviewAspect{
			ID:          a.ID.String(),
			ChannelID:   a.ChannelID.String(),
			Label:       a.Label(l.locale, defaultLocale),
			Labels:      make([]*model.CompanyReviewAspectLabel, 0, len(a.Labels)),
			IsRequired:  a.IsRequired,
			SortOrder:   int32(a.SortOrder), //nolint:gosec // a position among at most a handful
			RetiredAt:   a.RetiredAt,
			RatingCount: int32(a.RatingCount), //nolint:gosec // a count of rows
		}
		for _, code := range a.Locales() {
			m.Labels = append(m.Labels, &model.CompanyReviewAspectLabel{Locale: code, Label: a.Labels[code]})
		}
		set.ordered = append(set.ordered, m)
		set.byID[a.ID] = m
	}
	return set
}

func (l *companyReviewAspectLabeller) channel(ctx context.Context, channelID uuid.UUID) (companyReviewChannelAspects, error) {
	if set, ok := l.byChannel[channelID]; ok {
		return set, nil
	}
	aspects, err := l.svc.Aspects(ctx, channelID)
	if err != nil {
		return companyReviewChannelAspects{}, err
	}
	set := l.aspects(ctx, channelID, aspects)
	l.byChannel[channelID] = set
	return set, nil
}

// review is everything an admin reads of a review. Nothing here is a guest's address - the domain never hands one out
func (l *companyReviewAspectLabeller) review(ctx context.Context, rev companyreview.Review) (*model.CompanyReview, error) {
	out := &model.CompanyReview{
		ID:                     rev.ID.String(),
		ChannelID:              rev.ChannelID.String(),
		Subject:                companyReviewSubjectModel(rev.Subject),
		Status:                 companyReviewStatusModel(rev.Status),
		Rating:                 int32(rev.Rating), //nolint:gosec // 1 to 5
		Comment:                rev.Comment,
		Locale:                 rev.Locale,
		AuthorName:             rev.AuthorName,
		VerifiedBuyer:          rev.VerifiedBuyer,
		CustomerID:             companyReviewIDPtr(rev.CustomerID),
		OrderID:                companyReviewIDPtr(rev.OrderID),
		Revision:               int32(rev.Revision), //nolint:gosec // a count of edits
		AspectRatings:          []*model.CompanyReviewAspectRating{},
		ModeratedAt:            rev.ModeratedAt,
		ModeratedBy:            companyReviewIDPtr(rev.ModeratedBy),
		ModeratedByIntegration: companyReviewIDPtr(rev.ModeratedByIntegration),
		ModerationNote:         rev.ModerationNote,
		Reply:                  rev.Reply,
		RepliedAt:              rev.RepliedAt,
		RepliedBy:              companyReviewIDPtr(rev.RepliedBy),
		RepliedByIntegration:   companyReviewIDPtr(rev.RepliedByIntegration),
		SubmittedAt:            rev.SubmittedAt,
		UpdatedAt:              rev.UpdatedAt,
	}
	// A review with no order has no order fields - never an empty number beside a null id
	if rev.OrderID != nil && rev.OrderNumber != "" {
		number := rev.OrderNumber
		out.OrderNumber = &number
	}
	if len(rev.AspectRatings) == 0 {
		return out, nil
	}
	set, err := l.channel(ctx, rev.ChannelID)
	if err != nil {
		return nil, err
	}
	for _, aspect := range set.ordered {
		id, _ := uuid.Parse(aspect.ID) //nolint:errcheck // written from a uuid when the aspect set was built
		if rating, ok := rev.AspectRatings[id]; ok {
			out.AspectRatings = append(out.AspectRatings, &model.CompanyReviewAspectRating{Aspect: aspect, Rating: int32(rating)}) //nolint:gosec // 1 to 5
		}
	}
	return out, nil
}

func companyReviewIDPtr(id *uuid.UUID) *string {
	if id == nil {
		return nil
	}
	s := id.String()
	return &s
}

func companyReviewSubjectModel(s companyreview.Subject) model.CompanyReviewSubject {
	if s == companyreview.SubjectCompany {
		return model.CompanyReviewSubjectCompany
	}
	return model.CompanyReviewSubjectOrder
}

func companyReviewStatusModel(s companyreview.Status) model.CompanyReviewStatus {
	switch s {
	case companyreview.StatusApproved:
		return model.CompanyReviewStatusApproved
	case companyreview.StatusRejected:
		return model.CompanyReviewStatusRejected
	}
	return model.CompanyReviewStatusPending
}

func modelToCompanyReviewStatus(s model.CompanyReviewStatus) companyreview.Status {
	switch s {
	case model.CompanyReviewStatusApproved:
		return companyreview.StatusApproved
	case model.CompanyReviewStatusRejected:
		return companyreview.StatusRejected
	}
	return companyreview.StatusPending
}

func companyReviewCountsModel(c companyreview.Counts) *model.CompanyReviewCounts {
	return &model.CompanyReviewCounts{
		Pending:  int32(c.Pending),  //nolint:gosec // a count of rows
		Approved: int32(c.Approved), //nolint:gosec // a count of rows
		Rejected: int32(c.Rejected), //nolint:gosec // a count of rows
		Total:    int32(c.Total()),  //nolint:gosec // a count of rows
	}
}

// The list's filter over the channels the caller may read - nil for every channel, which only a caller who reads
// them all is handed
func companyReviewListFilter(in *model.CompanyReviewFilter, channels []uuid.UUID) companyreview.ListFilter {
	f := companyreview.ListFilter{ChannelIDs: channels}
	if in == nil {
		return f
	}
	if in.Status != nil {
		status := modelToCompanyReviewStatus(*in.Status)
		f.Status = &status
	}
	if in.Rating != nil {
		rating := int(*in.Rating)
		f.Rating = &rating
	}
	f.Locale = deref(in.Locale)
	return f
}

// The set of aspects as the dashboard sends it. An id that isn't one names no aspect of this channel, and a locale
// given twice keeps its last label
func companyReviewAspectInputs(in []*model.CompanyReviewAspectInput) ([]companyreview.AspectInput, error) {
	out := make([]companyreview.AspectInput, 0, len(in))
	for _, a := range in {
		if a == nil {
			continue
		}
		aspect := companyreview.AspectInput{Labels: make(map[string]string, len(a.Labels)), IsRequired: a.IsRequired, Retired: a.Retired}
		if a.ID != nil && *a.ID != "" {
			id, err := uuid.Parse(*a.ID)
			if err != nil {
				return nil, companyreview.ErrUnknownAspect
			}
			aspect.ID = id
		}
		for _, l := range a.Labels {
			if l != nil {
				aspect.Labels[l.Locale] = l.Label
			}
		}
		out = append(out, aspect)
	}
	return out, nil
}
