package blog

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// A post with no locale or no title is refused before anything is read or written, as the author's mistake
func TestAPostMissingItsLocaleOrTitleIsInput(t *testing.T) {
	svc := &postService{}
	for name, in := range map[string]CreatePostInput{
		"no locale": {Slug: "spring-sale", Title: "Spring sale"},
		"no title":  {Slug: "spring-sale", Locale: "en"},
	} {
		_, err := svc.CreatePost(context.Background(), in)
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
