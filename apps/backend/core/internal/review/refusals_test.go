package review

import (
	"context"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

func TestAReviewCategoryWithNoSlugOrNameIsInput(t *testing.T) {
	svc := &Service{}
	for name, in := range map[string]CreateCategoryInput{"no slug": {Name: "Quality"}, "no name": {Slug: "quality"}} {
		_, err := svc.CreateCategory(context.Background(), in)
		if apperr.CodeOf(err) != "INVALID_INPUT" || apperr.ClassOf(err) != apperr.ClassValidation {
			t.Errorf("%s answered %s/%v (%v)", name, apperr.CodeOf(err), apperr.ClassOf(err), err)
		}
	}
}
