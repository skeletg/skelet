package emailtemplate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
)

// What an admin got wrong in the composer is a validation error by its type, whichever check found it - nothing reads its wording to decide
func TestWhatTheComposerRefusesIsClassedAsValidation(t *testing.T) {
	svc := NewService(fakeRepo{}, nil)
	ctx := context.Background()
	for name, err := range map[string]error{
		"an email with no name":     validateLibraryEmail(svc, LibraryEmail{}),
		"a block that fails":        svc.ValidateContent([]Block{{Type: "video"}}, EmailStyles{}),
		"a style out of range":      svc.ValidateContent(nil, EmailStyles{ContentWidth: 5}),
		"a block with no slug":      svc.SaveBlock(ctx, Snippet{Name: "S"}),
		"a field key that is wrong": svc.SaveBlock(ctx, Snippet{Slug: "s", Name: "S", Fields: []FieldDef{{Key: "Not A Key"}}}),
		"a group with no name":      second(svc.CreateEmailGroup(ctx, "  ")),
		"a slot that is not one":    svc.AssignSlot(ctx, uuid.New(), "no_such_slot"),
		"a costly scripted block":   svc.SaveBlock(ctx, scripted(`{% for i in (1..100000000) %}x{% endfor %}`)),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if got := apperr.ClassOf(err); got != apperr.ClassValidation {
			t.Errorf("%s: class %s, want VALIDATION - %v", name, got, err)
		}
	}
	if err := svc.ValidateContent([]Block{{Type: "heading", Text: "ok"}, {Type: "video"}}, EmailStyles{}); err == nil || !strings.HasPrefix(err.Error(), "block 2: ") {
		t.Errorf("the message should still say which block: %v", err)
	}
}

// Liquid's own verdict on a template is what the admin needs to read to fix it, so it travels in the refusal and not as a fault
func TestABrokenScriptedTemplateSaysWhatLiquidSaid(t *testing.T) {
	svc := NewService(fakeRepo{}, nil)
	err := svc.SaveBlock(context.Background(), scripted(`{% if %}`))
	if err == nil || apperr.ClassOf(err) != apperr.ClassValidation || !strings.HasPrefix(err.Error(), "scripted block: ") || len(err.Error()) <= len("scripted block: ") {
		t.Errorf("a broken template: class %s, message %q - want VALIDATION with Liquid's own words", apperr.ClassOf(err), err)
	}
	err = svc.SaveBlock(context.Background(), scripted(`{% capture s %}x{% endcapture %}`))
	if apperr.CodeOf(err) != "EMAIL_SCRIPT_NO_CAPTURE" || apperr.ClassOf(err) != apperr.ClassValidation {
		t.Errorf("a capture: code %q class %s, want EMAIL_SCRIPT_NO_CAPTURE and VALIDATION - %v", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}
}

type failingLookups struct {
	fakeRepo
	err error
}

func (f failingLookups) GetLibraryEmail(context.Context, uuid.UUID) (LibraryEmail, bool, error) {
	return LibraryEmail{}, false, f.err
}

func (f failingLookups) GetRevision(context.Context, uuid.UUID) (EmailRevision, bool, error) {
	return EmailRevision{}, false, f.err
}

// A lookup that failed is not a thing that isn't there: the admin was told "not found" for a database that was down
func TestALookupThatFailedIsNotAMiss(t *testing.T) {
	down := errors.New("pq: connection refused")
	svc := NewService(failingLookups{err: down}, nil)
	ctx := context.Background()
	for name, err := range map[string]error{
		"assigning a slot":           svc.AssignSlot(ctx, uuid.New(), KeyOrderConfirmation),
		"finding a revision's email": second(svc.RevisionEmailID(ctx, uuid.New())),
		"restoring a revision":       second(svc.RestoreRevision(ctx, uuid.New(), nil)),
	} {
		if !errors.Is(err, down) || apperr.ClassOf(err) == apperr.ClassNotFound {
			t.Errorf("%s: %v (class %s), want the failure itself", name, err, apperr.ClassOf(err))
		}
	}

	missing := NewService(fakeRepo{}, nil)
	for name, err := range map[string]error{
		"assigning a slot":           missing.AssignSlot(ctx, uuid.New(), KeyOrderConfirmation),
		"finding a revision's email": second(missing.RevisionEmailID(ctx, uuid.New())),
		"restoring a revision":       second(missing.RestoreRevision(ctx, uuid.New(), nil)),
	} {
		if apperr.ClassOf(err) != apperr.ClassNotFound {
			t.Errorf("%s with nothing there: %v (class %s), want NOT_FOUND", name, err, apperr.ClassOf(err))
		}
	}
}

func second[T any](_ T, err error) error { return err }
