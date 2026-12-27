package companyreview

import (
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// validate holds a submission to what the channel's form asks: an overall rating from 1 to 5, a comment within its
// limit, and a rating from 1 to 5 for each of the aspects named - which must all be active here, with every required
// one among them. It returns the comment trimmed and the ratings as they are to be stored
func validate(in SubmitInput, active []Aspect) (string, map[uuid.UUID]int, error) {
	if in.Rating < 1 || in.Rating > 5 {
		return "", nil, ErrRatingRequired
	}
	comment := strings.TrimSpace(in.Comment)
	if utf8.RuneCountInString(comment) > MaxCommentLen {
		return "", nil, ErrFieldTooLong
	}
	asked := make(map[uuid.UUID]Aspect, len(active))
	for _, a := range active {
		asked[a.ID] = a
	}
	ratings := make(map[uuid.UUID]int, len(in.AspectRatings))
	for aspectID, rating := range in.AspectRatings {
		if _, ok := asked[aspectID]; !ok {
			return "", nil, ErrUnknownAspect
		}
		if rating < 1 || rating > 5 {
			return "", nil, ErrRatingRequired
		}
		ratings[aspectID] = rating
	}
	for _, a := range active {
		if _, rated := ratings[a.ID]; a.IsRequired && !rated {
			return "", nil, ErrAspectRequired
		}
	}
	return comment, ratings, nil
}
