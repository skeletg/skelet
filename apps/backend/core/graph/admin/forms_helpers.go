package admin

// Lives here rather than forms.resolvers.go - gqlgen evicts non-resolver funcs from generated resolver files

import (
	"context"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/graph/admin/model"
	"github.com/skeletg/skelet/apps/backend/core/internal/signupform"
	"github.com/skeletg/skelet/apps/backend/core/lib/applog"
)

func formToModel(f signupform.Form, submissions int) *model.SignupForm {
	var seg *string
	if f.TargetSegmentID != nil {
		s := f.TargetSegmentID.String()
		seg = &s
	}
	return &model.SignupForm{
		ID: f.ID.String(), ChannelID: f.ChannelID.String(), Slug: f.Slug, Name: f.Name, Status: f.Status,
		Type: f.Type, Heading: f.Heading, Body: f.Body, ButtonLabel: f.ButtonLabel, SuccessMessage: f.SuccessMessage,
		CollectName: f.CollectName, ConsentKind: f.ConsentKind, TargetSegmentID: seg, TriggerFlow: f.TriggerFlow,
		Display: &model.SignupFormDisplay{
			Trigger: orStr(f.Display.Trigger, "immediate"), DelaySeconds: int32(f.Display.DelaySeconds),
			ScrollPercent: int32(f.Display.ScrollPercent), FrequencyDays: int32(f.Display.FrequencyDays),
		},
		SubmissionCount: int32(submissions),
	}
}

func orStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func saveInputToForm(in model.SaveSignupFormInput, channelID uuid.UUID) (signupform.SaveInput, error) {
	var seg *uuid.UUID
	if in.TargetSegmentID != nil && *in.TargetSegmentID != "" {
		id, err := uuid.Parse(*in.TargetSegmentID)
		if err != nil {
			return signupform.SaveInput{}, errInvalidID("targetSegmentId", err)
		}
		seg = &id
	}
	return signupform.SaveInput{
		ChannelID: channelID, Slug: in.Slug, Name: in.Name, Status: in.Status, Type: in.Type,
		Heading: in.Heading, Body: in.Body, ButtonLabel: in.ButtonLabel, SuccessMessage: in.SuccessMessage,
		CollectName: in.CollectName, ConsentKind: in.ConsentKind, TargetSegmentID: seg, TriggerFlow: in.TriggerFlow,
		Display: signupform.DisplayConfig{
			Trigger: in.Display.Trigger, DelaySeconds: int(in.Display.DelaySeconds),
			ScrollPercent: int(in.Display.ScrollPercent), FrequencyDays: int(in.Display.FrequencyDays),
		},
	}, nil
}

// signupFormSubmissions is the count shown beside a form. A count that cannot be read shows as 0 and is logged with the form, so the form itself still opens
func (r *Resolver) signupFormSubmissions(ctx context.Context, formID uuid.UUID) int64 {
	n, err := r.FormSvc.SubmissionCount(ctx, formID)
	applog.Survived(ctx, err, "signup form shown without its submission count", "form_id", formID)
	return n
}
