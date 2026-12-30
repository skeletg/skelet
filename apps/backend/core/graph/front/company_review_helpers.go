package front

import (
	"context"

	"github.com/google/uuid"

	model1 "github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/channel"
	"github.com/skeletg/skelet/apps/backend/core/internal/companyreview"
	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// Who is asking: the customer signed in to this channel, else a guest by the address they give - which opens nothing
// until the service finds an order it belongs to. A session for another channel is nobody here
func companyReviewAuthor(ctx context.Context, guestEmail *string) companyreview.Author {
	if id := channel.OptionalCustomerID(ctx); id != nil {
		return companyreview.Author{CustomerID: id}
	}
	return companyreview.Author{GuestEmail: orZero(guestEmail)}
}

// An aspect id that isn't one is an aspect the channel doesn't ask about, and one aspect is rated once
func companyReviewAspectRatings(in []*model.CompanyReviewAspectRatingInput) (map[uuid.UUID]int, error) {
	out := make(map[uuid.UUID]int, len(in))
	for _, r := range in {
		if r == nil {
			continue
		}
		id, err := uuid.Parse(r.AspectID)
		if err != nil {
			return nil, companyreview.ErrUnknownAspect
		}
		if _, twice := out[id]; twice {
			return nil, companyreview.ErrUnknownAspect
		}
		out[id] = int(r.Rating)
	}
	return out, nil
}

// What an optional argument holds, the zero value when it was left out
func orZero[T any](v *T) T {
	if v == nil {
		var zero T
		return zero
	}
	return *v
}

// The channel's aspects as a page in the locale shows them, by id and in form order
type companyReviewAspectSet struct {
	ordered []*model1.CompanyReviewAspect
	byID    map[uuid.UUID]*model1.CompanyReviewAspect
}

func companyReviewAspects(ctx context.Context, aspects []companyreview.Aspect, locale string) companyReviewAspectSet {
	defaultLocale := ""
	if sv, ok := channel.FromContext(ctx); ok {
		defaultLocale = sv.DefaultLocale
	}
	set := companyReviewAspectSet{
		ordered: make([]*model1.CompanyReviewAspect, 0, len(aspects)),
		byID:    make(map[uuid.UUID]*model1.CompanyReviewAspect, len(aspects)),
	}
	for _, a := range aspects {
		m := &model1.CompanyReviewAspect{ID: a.ID.String(), Label: a.Label(locale, defaultLocale), IsRequired: a.IsRequired}
		set.ordered = append(set.ordered, m)
		set.byID[a.ID] = m
	}
	return set
}

// A review's ratings of the aspects in the set, in form order. What it says about an aspect outside the set - a
// retired one - is left out
func (s companyReviewAspectSet) ratings(rated map[uuid.UUID]int) []*model1.CompanyReviewAspectRating {
	out := make([]*model1.CompanyReviewAspectRating, 0, len(rated))
	for _, aspect := range s.ordered {
		id, _ := uuid.Parse(aspect.ID) //nolint:errcheck // written from a uuid when the aspect set was built
		if rating, ok := rated[id]; ok {
			out = append(out, &model1.CompanyReviewAspectRating{Aspect: aspect, Rating: int32(rating)}) //nolint:gosec // 1 to 5
		}
	}
	return out
}

func companyReviewSubjectModel(s companyreview.Subject) model1.CompanyReviewSubject {
	if s == companyreview.SubjectCompany {
		return model1.CompanyReviewSubjectCompany
	}
	return model1.CompanyReviewSubjectOrder
}

func companyReviewStatusModel(s companyreview.Status) model1.CompanyReviewStatus {
	switch s {
	case companyreview.StatusApproved:
		return model1.CompanyReviewStatusApproved
	case companyreview.StatusRejected:
		return model1.CompanyReviewStatusRejected
	}
	return model1.CompanyReviewStatusPending
}

func companyReviewSummaryModel(ctx context.Context, sum companyreview.Summary, locale string) *model.CompanyReviewSummary {
	out := &model.CompanyReviewSummary{
		Enabled:      sum.Enabled,
		Subject:      companyReviewSubjectModel(sum.Subject),
		Count:        int32(sum.Count), //nolint:gosec // a count of rows
		Average:      sum.Average,
		Distribution: make([]int32, 0, len(sum.Distribution)),
		Aspects:      make([]*model.CompanyReviewAspectAverage, 0, len(sum.Aspects)),
	}
	for _, n := range sum.Distribution {
		out.Distribution = append(out.Distribution, int32(n)) //nolint:gosec // a count of rows
	}
	asked := make([]companyreview.Aspect, 0, len(sum.Aspects))
	for _, a := range sum.Aspects {
		asked = append(asked, a.Aspect)
	}
	aspects := companyReviewAspects(ctx, asked, locale)
	for i, a := range sum.Aspects {
		out.Aspects = append(out.Aspects, &model.CompanyReviewAspectAverage{
			Aspect:  aspects.ordered[i],
			Average: a.Average,
			Count:   int32(a.Count), //nolint:gosec // a count of rows
		})
	}
	return out
}

// What anyone may read of a review. The struct it is built from holds the moderation note and who decided; none of it is copied
func publicCompanyReviewModel(rev companyreview.Review, aspects companyReviewAspectSet) *model.PublicCompanyReview {
	return &model.PublicCompanyReview{
		ID:            rev.ID.String(),
		Rating:        int32(rev.Rating), //nolint:gosec // 1 to 5
		Comment:       rev.Comment,
		Locale:        rev.Locale,
		AuthorName:    rev.AuthorName,
		VerifiedBuyer: rev.VerifiedBuyer,
		AspectRatings: aspects.ratings(rev.AspectRatings),
		Reply:         rev.Reply,
		RepliedAt:     rev.RepliedAt,
		SubmittedAt:   rev.SubmittedAt,
	}
}

// The author's own review. It shows where moderation left it, and never why - the note is the admins'
func myCompanyReviewModel(rev companyreview.Review, editable bool, aspects companyReviewAspectSet) *model.MyCompanyReview {
	out := &model.MyCompanyReview{
		ID:            rev.ID.String(),
		Subject:       companyReviewSubjectModel(rev.Subject),
		Status:        companyReviewStatusModel(rev.Status),
		Editable:      editable,
		Rating:        int32(rev.Rating), //nolint:gosec // 1 to 5
		Comment:       rev.Comment,
		Locale:        rev.Locale,
		AspectRatings: aspects.ratings(rev.AspectRatings),
		Reply:         rev.Reply,
		SubmittedAt:   rev.SubmittedAt,
	}
	if rev.OrderNumber != "" {
		number := rev.OrderNumber
		out.OrderNumber = &number
	}
	return out
}

func companyReviewFormModel(form companyreview.Form, aspects companyReviewAspectSet) *model.CompanyReviewForm {
	out := &model.CompanyReviewForm{
		CanWrite: form.CanWrite(),
		Subject:  companyReviewSubjectModel(form.Subject),
		Aspects:  aspects.ordered,
	}
	if form.Refusal != nil {
		code := apperr.CodeOf(form.Refusal)
		out.Refusal = &code
	}
	if form.Existing != nil {
		out.Existing = myCompanyReviewModel(*form.Existing, form.Editable, aspects)
	}
	return out
}
