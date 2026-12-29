package media

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/skeletg/skelet/apps/backend/core/lib/objstore"
)

// The resizer used to read the whole original before it checked anything, so a request for a thumbnail of a 2 GB video
// read 2 GB - the size is in the store's index, and asking for it costs nothing
func TestAnOversizedOriginalIsRefusedWithoutBeingRead(t *testing.T) {
	store := newFakeStore()
	store.objects["reviews/clip.mp4"] = make([]byte, 4<<10)
	tr := NewTransformer(store)
	tr.SetMaxSourceBytes(1 << 10)

	_, _, err := tr.Transform(context.Background(), "reviews/clip.mp4", 320, 0, 0.5, 0.5, false)
	if !errors.Is(err, ErrSourceTooLarge) {
		t.Fatalf("err = %v, want ErrSourceTooLarge", err)
	}
	if n := store.originals.Load(); n != 0 {
		t.Errorf("the original was read %d times, want it refused on its size alone", n)
	}
}

func TestAnOriginalWithinTheByteLimitStillRenders(t *testing.T) {
	store := newFakeStore()
	store.objects["a.png"] = pngBytes(t, 64, 64)
	tr := NewTransformer(store)
	tr.SetMaxSourceBytes(int64(len(store.objects["a.png"])))

	if _, _, err := tr.Transform(context.Background(), "a.png", 160, 0, 0.5, 0.5, false); err != nil {
		t.Fatalf("an original exactly at the limit: %v", err)
	}
}

func TestSetMaxSourceBytesIgnoresNonPositive(t *testing.T) {
	tr := NewTransformer(nil)
	if tr.maxSourceBytes != defaultMaxSourceBytes {
		t.Fatalf("default = %d", tr.maxSourceBytes)
	}
	tr.SetMaxSourceBytes(0)
	if tr.maxSourceBytes != defaultMaxSourceBytes {
		t.Fatal("0 overrode the default")
	}
	if tr.ForStore(nil).maxSourceBytes != defaultMaxSourceBytes {
		t.Fatal("a second store lost the limit")
	}
}

// A refusal that the same bytes will always earn is remembered, so asking again costs the store nothing
func TestARefusalIsRememberedForAMinute(t *testing.T) {
	for name, tc := range map[string]struct {
		object []byte
		setup  func(*Transformer)
		want   error
	}{
		"too many bytes":  {make([]byte, 4<<10), func(tr *Transformer) { tr.SetMaxSourceBytes(1 << 10) }, ErrSourceTooLarge},
		"too many pixels": {nil, func(tr *Transformer) { tr.SetMaxSourcePixels(100) }, ErrSourceTooLarge},
		"not an image":    {[]byte("<html><script>alert(1)</script></html>"), func(*Transformer) {}, ErrUnsupportedSource},
	} {
		t.Run(name, func(t *testing.T) {
			store := newFakeStore()
			if tc.object == nil {
				tc.object = pngBytes(t, 64, 64)
			}
			store.objects["src"] = tc.object
			tr := NewTransformer(store)
			tc.setup(tr)
			now := time.Unix(1_800_000_000, 0)
			tr.refused.now = func() time.Time { return now }

			if _, _, err := tr.Transform(context.Background(), "src", 320, 0, 0.5, 0.5, false); !errors.Is(err, tc.want) {
				t.Fatalf("first ask: %v, want %v", err, tc.want)
			}
			originals, heads, reads := store.originals.Load(), store.heads.Load(), store.reads.Load()

			now = now.Add(refusalTTL - time.Second)
			if _, _, err := tr.Transform(context.Background(), "src", 640, 0, 0.5, 0.5, false); !errors.Is(err, tc.want) {
				t.Fatalf("second ask, another width: %v, want the same %v", err, tc.want)
			}
			if store.originals.Load() != originals || store.heads.Load() != heads || store.reads.Load() != reads {
				t.Errorf("a remembered refusal went back to the store: originals %d->%d, heads %d->%d, cache reads %d->%d",
					originals, store.originals.Load(), heads, store.heads.Load(), reads, store.reads.Load())
			}

			now = now.Add(2 * time.Second)
			if _, _, err := tr.Transform(context.Background(), "src", 320, 0, 0.5, 0.5, false); !errors.Is(err, tc.want) {
				t.Fatalf("after the minute: %v, want %v", err, tc.want)
			}
			if store.heads.Load() == heads {
				t.Error("the refusal outlived its minute - the store was never asked again")
			}
		})
	}
}

// An original that isn't there yet, or a store that is down, says nothing about the next request
func TestAMissingOriginalIsNotRemembered(t *testing.T) {
	store := newFakeStore()
	tr := NewTransformer(store)

	if _, _, err := tr.Transform(context.Background(), "late.png", 160, 0, 0.5, 0.5, false); !errors.Is(err, objstore.ErrObjectNotFound) {
		t.Fatalf("a missing original: %v, want ErrObjectNotFound", err)
	}
	store.mu.Lock()
	store.objects["late.png"] = pngBytes(t, 64, 64)
	store.mu.Unlock()
	if _, _, err := tr.Transform(context.Background(), "late.png", 160, 0, 0.5, 0.5, false); err != nil {
		t.Fatalf("the original arrived, and the earlier miss was held against it: %v", err)
	}
}

// A key means one file in one store - the private store's copy of a key is not the public store's
func TestASecondStoreKeepsItsOwnRefusals(t *testing.T) {
	public, private := newFakeStore(), newFakeStore()
	public.objects["k"] = []byte("not an image")
	private.objects["k"] = pngBytes(t, 64, 64)
	tr := NewTransformer(public)
	if _, _, err := tr.Transform(context.Background(), "k", 160, 0, 0.5, 0.5, false); !errors.Is(err, ErrUnsupportedSource) {
		t.Fatalf("public: %v", err)
	}
	if _, _, err := tr.ForStore(private).Transform(context.Background(), "k", 160, 0, 0.5, 0.5, false); err != nil {
		t.Fatalf("the private store's picture was refused on the public store's memory: %v", err)
	}
}

func TestRefusalsAreBounded(t *testing.T) {
	r := newRefusals()
	now := time.Unix(1_800_000_000, 0)
	r.now = func() time.Time { return now }
	for i := range maxRefusals + 50 {
		now = now.Add(time.Millisecond)
		_ = r.remember(time.Duration(i).String(), ErrSourceTooLarge)
	}
	if n := len(r.at); n > maxRefusals {
		t.Errorf("%d refusals held, want at most %d", n, maxRefusals)
	}
}
