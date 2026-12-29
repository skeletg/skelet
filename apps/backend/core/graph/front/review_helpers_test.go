package front

import (
	"testing"

	"github.com/google/uuid"

	adminmodel "github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	frontmodel "github.com/skeletg/skelet/apps/backend/core/graph/front/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/review"
)

func rating(n int32) *int32 { return &n }

func answer(r *int32) *adminmodel.ReviewAnswer { return &adminmodel.ReviewAnswer{Rating: r} }

// The star count on the PDP is this average, so a non-rating answer counted as a zero would drag every product's score down
func TestComputeOverallRatingAveragesOnlyRatedAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		answers []*adminmodel.ReviewAnswer
		want    *float64
	}{
		"single":             {[]*adminmodel.ReviewAnswer{answer(rating(4))}, ptrF(4)},
		"whole average":      {[]*adminmodel.ReviewAnswer{answer(rating(4)), answer(rating(2))}, ptrF(3)},
		"fractional average": {[]*adminmodel.ReviewAnswer{answer(rating(5)), answer(rating(4))}, ptrF(4.5)},
		"free-text ignored":  {[]*adminmodel.ReviewAnswer{answer(rating(4)), answer(nil)}, ptrF(4)},
		"nil entry ignored":  {[]*adminmodel.ReviewAnswer{answer(rating(4)), nil}, ptrF(4)},
		"only unrated":       {[]*adminmodel.ReviewAnswer{answer(nil), nil}, nil},
		"no answers":         {nil, nil},
		"empty":              {[]*adminmodel.ReviewAnswer{}, nil},
		"a legitimate zero":  {[]*adminmodel.ReviewAnswer{answer(rating(0)), answer(rating(4))}, ptrF(2)},
	} {
		got := computeOverallRating(tc.answers)
		switch {
		case tc.want == nil && got != nil:
			t.Errorf("%s: computeOverallRating = %v, want nil so the PDP renders no score", name, *got)
		case tc.want != nil && got == nil:
			t.Errorf("%s: computeOverallRating = nil, want %v", name, *tc.want)
		case tc.want != nil && *got != *tc.want:
			t.Errorf("%s: computeOverallRating = %v, want %v", name, *got, *tc.want)
		}
	}
}

func ptrF(f float64) *float64 { return &f }

func i32(n int32) *int32 { return &n }

// The nullable list arguments become one page description - the schema's defaults when absent, and a caller can't ask for more than a page or a negative offset
func TestReviewListOptionsDefaultsAndCaps(t *testing.T) {
	if got := reviewListOptions(nil, nil, nil, nil); got != (review.ListOptions{Limit: 10, Sort: review.SortNewest}) {
		t.Errorf("no arguments = %+v, want the first ten, newest first", got)
	}
	if got := reviewListOptions(i32(100000), i32(-5), nil, nil); got.Limit != maxReviewPage || got.Offset != 0 {
		t.Errorf("limit 100000, offset -5 = %+v, want the %d cap and offset 0", got, maxReviewPage)
	}
	if got := reviewListOptions(i32(0), nil, nil, nil); got.Limit != 1 {
		t.Errorf("limit 0 = %d, want at least one", got.Limit)
	}
	media := true
	for sort, want := range map[frontmodel.ReviewSort]review.Sort{
		frontmodel.ReviewSortNewest:  review.SortNewest,
		frontmodel.ReviewSortOldest:  review.SortOldest,
		frontmodel.ReviewSortHighest: review.SortHighest,
		frontmodel.ReviewSortLowest:  review.SortLowest,
	} {
		got := reviewListOptions(i32(20), i32(40), &sort, &media)
		if got != (review.ListOptions{Limit: 20, Offset: 40, Sort: want, MediaOnly: true}) {
			t.Errorf("%s = %+v, want sort %q on the asked page with the media filter", sort, got, want)
		}
	}
}

// The storefront renders a different control per input type, so collapsing two onto one shows the wrong widget
func TestInputTypeToModelIsInjective(t *testing.T) {
	inputs := []review.InputType{review.InputTypeRating1To5, review.InputTypeYesNo, review.InputTypeFreeText}
	seen := make(map[adminmodel.ReviewQuestionInputType]review.InputType, len(inputs))
	for _, in := range inputs {
		got := inputTypeToModel(in)
		if prev, dup := seen[got]; dup {
			t.Errorf("%q and %q both map to %q", in, prev, got)
		}
		seen[got] = in
	}
	// an unknown type falls back to the rating control, which is the only one that can render a star row
	for _, in := range []review.InputType{"", "slider", "RATING_1_5"} {
		if got := inputTypeToModel(in); got != adminmodel.ReviewQuestionInputTypeRating1_5 {
			t.Errorf("inputTypeToModel(%q) = %q, want the rating fallback", in, got)
		}
	}
}

// The front Label resolver reads Content, and AllContent has to carry the same row so either read path works
func TestReviewQuestionToModelMirrorsContentIntoAllContent(t *testing.T) {
	q := review.Question{
		ID: uuid.New(), Slug: "fit", InputType: review.InputTypeRating1To5,
		IsRequired: true, AllowComment: true, SortOrder: 3,
		Content: &review.QuestionContent{Locale: "de", Label: "Passform", HelpText: "Wie faellt sie aus"},
	}

	got := reviewQuestionToModel(q)
	if got.Slug != "fit" || !got.IsRequired || !got.AllowComment || got.SortOrder != 3 {
		t.Errorf("question = %+v, want the scalar fields carried through", got)
	}
	if got.Content == nil {
		t.Fatal("Content = nil, want the hydrated row")
	}
	if got.Content.Label != "Passform" || got.Content.Locale != "de" {
		t.Errorf("content = %+v, want the localized row", got.Content)
	}
	if len(got.AllContent) != 1 || got.AllContent[0] != got.Content {
		t.Errorf("AllContent = %+v, want it to hold the same row Content does", got.AllContent)
	}
}

// A question with no content for the active locale must leave both fields alone rather than emit a blank label
func TestReviewQuestionToModelWithNoContent(t *testing.T) {
	got := reviewQuestionToModel(review.Question{ID: uuid.New(), Slug: "fit", InputType: review.InputTypeYesNo})
	if got.Content != nil {
		t.Errorf("Content = %+v, want nil when nothing was hydrated", got.Content)
	}
	if len(got.AllContent) != 0 {
		t.Errorf("AllContent = %+v, want it empty", got.AllContent)
	}
}

// A malformed id has to fail here rather than travel down into the service as a zero uuid
func TestProductIDFromObj(t *testing.T) {
	id := uuid.New()
	got, err := productIDFromObj(&adminmodel.Product{ID: id.String()})
	if err != nil || got != id {
		t.Errorf("productIDFromObj = (%v, %v), want %v", got, err, id)
	}

	for name, obj := range map[string]*adminmodel.Product{
		"nil object": nil,
		"empty id":   {ID: ""},
		"garbage id": {ID: "not-a-uuid"},
	} {
		got, err := productIDFromObj(obj)
		if err == nil {
			t.Errorf("%s: productIDFromObj = %v, want an error", name, got)
		}
		if got != uuid.Nil {
			t.Errorf("%s: productIDFromObj returned %v alongside the error, want uuid.Nil", name, got)
		}
	}
}

// A rejected review's files are on their way out of the media store. Until this, the storefront handed their addresses to
// the review's author for as long as they asked
func TestARejectedReviewShowsItsAuthorNoMedia(t *testing.T) {
	address := func(key string) string { return "https://cdn.test/" + key }
	photo := review.Media{ID: uuid.New(), AssetID: uuid.New(), ObjectKey: "reviews/p/front.jpg", MimeType: "image/jpeg"}
	hidden := review.Media{ID: uuid.New(), AssetID: uuid.New(), ObjectKey: "reviews/p/back.jpg", MimeType: "image/jpeg", Private: true}

	for status, want := range map[review.Status]int{review.StatusPending: 1, review.StatusApproved: 1, review.StatusRejected: 0} {
		rev := review.Review{ID: uuid.New(), Status: status, Media: []review.Media{photo, hidden}}
		got := reviewToModel(rev, address, nil)
		if len(got.Media) != want {
			t.Errorf("a %s review maps to %d files, want %d", status, len(got.Media), want)
		}
		for _, m := range got.Media {
			if m.URL != address(photo.ObjectKey) {
				t.Errorf("a %s review hands out %q - a file that is out of public reach has no address to give", status, m.URL)
			}
		}
		if ids := storefrontMedia(rev); len(ids) != want {
			t.Errorf("a %s review offers its author %d files to keep on a rewrite, want %d", status, len(ids), want)
		}
	}
}
