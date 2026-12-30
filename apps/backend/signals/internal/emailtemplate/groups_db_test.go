package emailtemplate

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/skeletg/skelet/apps/backend/core/lib/apperr"
	"github.com/skeletg/skelet/apps/backend/core/lib/testdb"
	db "github.com/skeletg/skelet/apps/backend/signals/internal/db/sqlc"
)

// The two ways a group write can be refused by what is already stored. Both used to reach the admin as the database's own sentence
func TestAGroupNameAlreadyTakenIsAConflictAndAMissingGroupIsAMiss(t *testing.T) {
	conn := testdb.RequireSignals(t)
	ctx := context.Background()
	svc := NewService(NewRepository(db.New(conn)), nil)

	name := "Winback " + uuid.NewString()[:8]
	g, err := svc.CreateEmailGroup(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateEmailGroup(ctx, name)
	if apperr.CodeOf(err) != "EMAIL_GROUP_NAME_TAKEN" || apperr.ClassOf(err) != apperr.ClassConflict || err.Error() != "another email group already uses that name" {
		t.Errorf("a second group of the same name: code %q class %s message %q", apperr.CodeOf(err), apperr.ClassOf(err), err)
	}

	if _, err := svc.RenameEmailGroup(ctx, g.ID, name+" renamed"); err != nil {
		t.Errorf("renaming a group that exists: %v", err)
	}
	_, err = svc.RenameEmailGroup(ctx, uuid.New(), "Nobody")
	if apperr.ClassOf(err) != apperr.ClassNotFound || err.Error() != "email group not found" {
		t.Errorf("renaming a group that isn't there: class %s message %q", apperr.ClassOf(err), err)
	}
}
