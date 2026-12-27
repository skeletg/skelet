package companyreview

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func formAspects() (required, optional Aspect, all []Aspect) {
	required = Aspect{ID: uuid.New(), IsRequired: true}
	optional = Aspect{ID: uuid.New()}
	return required, optional, []Aspect{required, optional}
}

// 3.1, 3.2: the overall rating is asked for and is 1 to 5
func TestTheOverallRatingIsFromOneToFive(t *testing.T) {
	for rating := -1; rating <= 7; rating++ {
		_, _, err := validate(SubmitInput{Rating: rating}, nil)
		if ok := rating >= 1 && rating <= 5; ok != (err == nil) {
			t.Errorf("rating %d: err = %v", rating, err)
		}
		if err != nil && !errors.Is(err, ErrRatingRequired) {
			t.Errorf("rating %d refused with %v, want ErrRatingRequired", rating, err)
		}
	}
}

// 3.3, 3.4: every required aspect is rated, and nothing is rated that the channel doesn't ask about
func TestAspectRatingsFollowTheChannelsForm(t *testing.T) {
	required, optional, asked := formAspects()
	retired := uuid.New() // not among the asked: a retired aspect, or another channel's
	for _, tc := range []struct {
		name    string
		ratings map[uuid.UUID]int
		want    error
	}{
		{"every aspect rated", map[uuid.UUID]int{required.ID: 5, optional.ID: 1}, nil},
		{"an optional aspect left out", map[uuid.UUID]int{required.ID: 3}, nil},
		{"a required aspect left out", map[uuid.UUID]int{optional.ID: 3}, ErrAspectRequired},
		{"no aspect rated at all", nil, ErrAspectRequired},
		{"an aspect the form doesn't ask about", map[uuid.UUID]int{required.ID: 3, retired: 4}, ErrUnknownAspect},
		{"an aspect rated 0", map[uuid.UUID]int{required.ID: 0}, ErrRatingRequired},
		{"an aspect rated 6", map[uuid.UUID]int{required.ID: 6}, ErrRatingRequired},
	} {
		_, ratings, err := validate(SubmitInput{Rating: 4, AspectRatings: tc.ratings}, asked)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
		if tc.want == nil && len(ratings) != len(tc.ratings) {
			t.Errorf("%s: %d ratings kept, want %d", tc.name, len(ratings), len(tc.ratings))
		}
	}
	// 5.8: a channel with no aspect asks for the overall rating and the comment alone
	if _, ratings, err := validate(SubmitInput{Rating: 4, Comment: "Fine"}, nil); err != nil || len(ratings) != 0 {
		t.Errorf("a form with no aspects: %v, %v", ratings, err)
	}
}

// 3.5: the comment's limit counts characters, so a script that takes more bytes gets the same room
func TestTheCommentIsLimitedInCharactersNotBytes(t *testing.T) {
	for _, char := range []string{"a", "ж", "語", "🙂"} {
		atLimit := strings.Repeat(char, MaxCommentLen)
		if comment, _, err := validate(SubmitInput{Rating: 5, Comment: atLimit}, nil); err != nil || comment != atLimit {
			t.Errorf("%d × %q (%d bytes): err = %v, want it taken whole", MaxCommentLen, char, len(atLimit), err)
		}
		if _, _, err := validate(SubmitInput{Rating: 5, Comment: atLimit + char}, nil); !errors.Is(err, ErrFieldTooLong) {
			t.Errorf("%d × %q: err = %v, want ErrFieldTooLong", MaxCommentLen+1, char, err)
		}
	}
	// The space around a comment is not part of it, and a review needs no comment
	if comment, _, err := validate(SubmitInput{Rating: 5, Comment: "  " + strings.Repeat("a", MaxCommentLen) + "\n "}, nil); err != nil || len(comment) != MaxCommentLen {
		t.Errorf("a padded comment at the limit: %d characters, %v", len(comment), err)
	}
	if comment, _, err := validate(SubmitInput{Rating: 5, Comment: "   "}, nil); err != nil || comment != "" {
		t.Errorf("a blank comment: %q, %v - want it taken as none", comment, err)
	}
}

// 7.9: a review shows its author as "First L."
func TestAnAuthorIsShownByFirstNameAndInitial(t *testing.T) {
	for _, tc := range []struct{ first, last, want string }{
		{"Mila", "Jovanović", "Mila J."},
		{" Mila ", " jovanović ", "Mila j."},
		{"Mila", "", "Mila"},
		{"", "Žarković", "Ž."},
		{"", "", ""},
	} {
		if got := shownName(tc.first, tc.last); got != tc.want {
			t.Errorf("shownName(%q, %q) = %q, want %q", tc.first, tc.last, got, tc.want)
		}
	}
}
