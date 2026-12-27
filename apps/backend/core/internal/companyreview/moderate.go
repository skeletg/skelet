package companyreview

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/auth"
)

// Get returns one review with its aspect ratings, whatever its status. Who may read it is the caller's to decide
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Review, error) {
	return s.repo.GetReview(ctx, id)
}

// List returns one page of the reviews the filter matches, newest first, and how many it matches in all
func (s *Service) List(ctx context.Context, filter ListFilter, limit, offset int) ([]Review, int, error) {
	counts, err := s.Counts(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	total := counts.In(filter.Status)
	if total == 0 {
		return []Review{}, 0, nil
	}
	limit, offset = page(limit, offset, defaultAdminPage, maxAdminPage)
	items, err := s.repo.ListReviews(ctx, filter, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// Counts returns how many reviews stand in each status under the filter's channels, rating and locale - what the
// list holds once that status is picked. The filter's own status is not looked at
func (s *Service) Counts(ctx context.Context, filter ListFilter) (Counts, error) {
	return s.repo.CountByStatus(ctx, filter)
}

// Approve publishes a review, recording who decided, when, and the note if one is given
func (s *Service) Approve(ctx context.Context, id uuid.UUID, by auth.Actor, note string) (Review, error) {
	return s.moderate(ctx, id, StatusApproved, by, note)
}

// Reject turns a review down, recording who decided, when, and the note if one is given
func (s *Service) Reject(ctx context.Context, id uuid.UUID, by auth.Actor, note string) (Review, error) {
	return s.moderate(ctx, id, StatusRejected, by, note)
}

// A decision repeated on a review that already stands there is recorded - the newer who, when and note - and
// announces nothing: for an integrator and for the storefront nothing changed
func (s *Service) moderate(ctx context.Context, id uuid.UUID, status Status, by auth.Actor, note string) (Review, error) {
	previous, err := s.repo.Moderate(ctx, id, status, by, strings.TrimSpace(note))
	if err != nil {
		return Review{}, err
	}
	rev, err := s.repo.GetReview(ctx, id)
	if err != nil {
		return Review{}, err
	}
	if previous == status || s.bus == nil {
		return rev, nil
	}
	if status == StatusApproved {
		s.bus.Publish(ctx, &Approved{describe(rev)})
	} else {
		s.bus.Publish(ctx, &Rejected{describe(rev)})
	}
	return rev, nil
}

// Reply sets the company's public answer to an approved review, or takes it back when the reply is blank
func (s *Service) Reply(ctx context.Context, id uuid.UUID, by auth.Actor, reply string) (Review, error) {
	reply = strings.TrimSpace(reply)
	var (
		changed bool
		err     error
	)
	if reply == "" {
		changed, err = s.repo.ClearReply(ctx, id)
	} else {
		changed, err = s.repo.SetReply(ctx, id, by, reply)
	}
	if err != nil {
		return Review{}, err
	}
	rev, err := s.repo.GetReview(ctx, id)
	if err != nil {
		return Review{}, err
	}
	if reply != "" && !changed {
		return Review{}, ErrNotApproved
	}
	// A storefront shows an answer under an approved review only, so only there did what it shows change
	if changed && rev.Status == StatusApproved && s.bus != nil {
		s.bus.Publish(ctx, &Changed{ReviewID: &rev.ID, ChannelID: rev.ChannelID})
	}
	return rev, nil
}
