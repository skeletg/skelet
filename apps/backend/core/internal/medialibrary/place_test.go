package medialibrary

import (
	"context"
	"errors"
	"testing"
)

// What a rejected review needs of the library: its pictures out of the media store, resized copies and all, and back again
// if the rejection is undone
func TestPlaceTakesAFileOutOfPublicReachAndBack(t *testing.T) {
	svc, open, vault, repo := twoHalves()
	ctx := context.Background()
	a := seedIn(repo, open, Public, "reviews/p1", "front.jpg")
	other := seedIn(repo, open, Public, "reviews/p1", "back.jpg")
	copies := []string{"derived/w640-webp/" + a.ObjectKey, "derived/w320/" + a.ObjectKey}
	kept := "derived/w640-webp/" + other.ObjectKey
	for _, k := range append(copies, kept) {
		open.objects[k] = true
	}

	if err := svc.Place(ctx, a.ID, Private); err != nil {
		t.Fatal(err)
	}
	hidden := repo.assets[a.ID]
	if hidden.Visibility != Private || hidden.DirectoryPrefix != "reviews/p1" || hidden.Filename != "front.jpg" {
		t.Fatalf("after going private the row is %s in %q as %q, want private in the same folder under the same name", hidden.Visibility, hidden.DirectoryPrefix, hidden.Filename)
	}
	if !vault.objects[hidden.ObjectKey] {
		t.Error("the private store does not hold the file")
	}
	if open.objects[a.ObjectKey] || open.objects[hidden.ObjectKey] {
		t.Error("the original is still in the media store")
	}
	for _, k := range copies {
		if open.objects[k] {
			t.Errorf("a resized copy is still public: %s", k)
		}
	}
	if !open.objects[other.ObjectKey] || !open.objects[kept] {
		t.Error("another file, or its resized copy, went with it")
	}

	// Asked again, there is nothing to do - and nothing is read to find that out
	reads := vault.reads + open.reads
	if err := svc.Place(ctx, a.ID, Private); err != nil || vault.reads+open.reads != reads {
		t.Errorf("placing a file where it already is: %v, with %d reads of the stores", err, vault.reads+open.reads-reads)
	}

	if err := svc.Place(ctx, a.ID, Public); err != nil {
		t.Fatal(err)
	}
	shown := repo.assets[a.ID]
	if shown.Visibility != Public || !open.objects[shown.ObjectKey] {
		t.Errorf("after coming back the row is %s and the media store holds the file: %v", shown.Visibility, open.objects[shown.ObjectKey])
	}
	if vault.objects[hidden.ObjectKey] {
		t.Error("the private store still holds a file that is public again")
	}
}

// A file that could not be taken out of the media store is not private, and must not be recorded as private
func TestPlaceFailsClosedWhenTheOriginalCannotBeRemoved(t *testing.T) {
	svc, open, vault, repo := twoHalves()
	a := seedIn(repo, open, Public, "reviews/p1", "front.jpg")
	open.failDelete[a.ObjectKey] = true

	err := svc.Place(context.Background(), a.ID, Private)
	if !errors.Is(err, ErrStillPublic) {
		t.Fatalf("a failed removal: %v, want ErrStillPublic", err)
	}
	if got := repo.assets[a.ID]; got.Visibility != Public || got.ObjectKey != a.ObjectKey {
		t.Errorf("the row says %s at %s while the file is still public at %s", got.Visibility, got.ObjectKey, a.ObjectKey)
	}
	if len(vault.objects) != 0 {
		t.Errorf("the private store was left holding %d objects by a move that did not happen", len(vault.objects))
	}
}

func TestPlaceHasNothingToDo(t *testing.T) {
	ctx := context.Background()

	t.Run("with no private store", func(t *testing.T) {
		svc, st, repo := fixture()
		a := seedIn(repo, st, Public, "reviews/p1", "front.jpg")
		if err := svc.Place(ctx, a.ID, Private); err != nil {
			t.Fatal(err)
		}
		if got := repo.assets[a.ID]; got.Visibility != Public || !st.objects[a.ObjectKey] {
			t.Errorf("with nowhere private to put it the file is now %s, in the store: %v", got.Visibility, st.objects[a.ObjectKey])
		}
	})

	t.Run("for a file that no longer exists", func(t *testing.T) {
		svc, _, _, _ := twoHalves()
		if err := svc.Place(ctx, [16]byte{1}, Private); err != nil {
			t.Errorf("a file with no row: %v, want nothing to do", err)
		}
	})

	// A review written before uploads were checked can name a file that was never sent. Its row moves; a pass that failed
	// on it would fail on it every time
	t.Run("but repoint the row of a file that never arrived", func(t *testing.T) {
		svc, open, vault, repo := twoHalves()
		a := seedIn(repo, open, Public, "reviews/p1", "front.jpg")
		delete(open.objects, a.ObjectKey)
		late := "derived/w640-webp/" + a.ObjectKey
		open.objects[late] = true

		if err := svc.Place(ctx, a.ID, Private); err != nil {
			t.Fatal(err)
		}
		if got := repo.assets[a.ID]; got.Visibility != Private || got.ObjectKey != a.ObjectKey {
			t.Errorf("the row is %s at %s, want private at the same key", got.Visibility, got.ObjectKey)
		}
		if open.objects[late] {
			t.Error("a resized copy outlived the original in the media store")
		}
		if len(vault.objects) != 0 {
			t.Error("something was written to the private store for a file that was never there")
		}
	})
}
