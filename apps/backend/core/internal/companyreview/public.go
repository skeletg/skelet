package companyreview

import (
	"context"

	"github.com/google/uuid"
)

// Summary returns what a storefront says of the channel: how many approved reviews, their average, how many gave
// each number of stars, and the average of each aspect the channel asks about. While the channel has company reviews
// off it says only that
func (s *Service) Summary(ctx context.Context, channelID uuid.UUID) (Summary, error) {
	if channelID == uuid.Nil {
		return Summary{}, ErrChannelRequired
	}
	settings := s.Settings(ctx, channelID)
	out := Summary{Enabled: settings.Enabled, Subject: settings.Subject, Aspects: []AspectAverage{}}
	if !settings.Enabled {
		return out, nil
	}
	sum, err := s.repo.Totals(ctx, channelID)
	if err != nil {
		return Summary{}, err
	}
	out.Count, out.Distribution = sum.count, sum.distribution
	if sum.count > 0 {
		out.Average = &sum.average
	}
	active, err := s.ActiveAspects(ctx, channelID)
	if err != nil {
		return Summary{}, err
	}
	rated, err := s.repo.AspectAverages(ctx, channelID)
	if err != nil {
		return Summary{}, err
	}
	for _, aspect := range active {
		average := rated[aspect.ID]
		average.Aspect = aspect
		out.Aspects = append(out.Aspects, average)
	}
	return out, nil
}

// PublicList returns one page of the channel's approved reviews, newest first, and how many there are - the same
// reviews Summary counts. Each says what its author rated among the aspects the channel still asks about. Nothing
// while the channel has company reviews off
func (s *Service) PublicList(ctx context.Context, channelID uuid.UUID, limit, offset int) ([]Review, int, error) {
	if channelID == uuid.Nil {
		return nil, 0, ErrChannelRequired
	}
	if !s.Settings(ctx, channelID).Enabled {
		return []Review{}, 0, nil
	}
	sum, err := s.repo.Totals(ctx, channelID)
	if err != nil {
		return nil, 0, err
	}
	if sum.count == 0 {
		return []Review{}, 0, nil
	}
	limit, offset = page(limit, offset, defaultPublicPage, maxPublicPage)
	items, err := s.repo.ListApproved(ctx, channelID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	active, err := s.ActiveAspects(ctx, channelID)
	if err != nil {
		return nil, 0, err
	}
	asked := make(map[uuid.UUID]bool, len(active))
	for _, aspect := range active {
		asked[aspect.ID] = true
	}
	for i := range items {
		for aspectID := range items[i].AspectRatings {
			if !asked[aspectID] {
				delete(items[i].AspectRatings, aspectID)
			}
		}
	}
	return items, sum.count, nil
}
