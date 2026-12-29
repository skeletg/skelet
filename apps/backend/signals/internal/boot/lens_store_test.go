package boot

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strings"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/lib/objstore"
)

func planFor(t *testing.T, env map[string]string) lensStorePlan {
	t.Helper()
	plan, err := lensStoreConfig(func(k string) string { return env[k] })
	if err != nil {
		t.Fatalf("%v: %v", env, err)
	}
	return plan
}

func with(base map[string]string, more ...string) map[string]string {
	env := maps.Clone(base)
	for i := 0; i+1 < len(more); i += 2 {
		env[more[i]] = more[i+1]
	}
	return env
}

var (
	s3Env = map[string]string{"S3_BUCKET_NAME": "media", "S3_PUBLIC_URL_BASE": "https://media.shop", "S3_PRESIGN_ENDPOINT_URL": "https://s3.shop"}
	fsEnv = map[string]string{"STORAGE_DRIVER": "filesystem", "STORAGE_DIR": "/data/media", "STORAGE_UPLOAD_URL": "https://api.shop", "STORAGE_SIGNING_KEY": "k"}
)

// Where recordings go, for what an operator has configured: a Lens store of its own, else the private store, else the
// media store. Anywhere but the media store they have no public address, nothing signs an upload into them, and the media
// store is kept in reach for the recordings already in it
func TestLensStoreChoice(t *testing.T) {
	place := func(c objstore.Config) string { return c.Bucket + c.Dir }
	for _, tc := range []struct {
		name       string
		env        map[string]string
		want       string
		wantBefore string
	}{
		{"s3, nothing named: the media store", s3Env, "media", ""},
		{"s3, a private store", with(s3Env, "PRIVATE_S3_BUCKET", "private"), "private", "media"},
		{"s3, a Lens store", with(s3Env, "LENS_S3_BUCKET", "lens"), "lens", "media"},
		{"s3, both: the Lens store wins", with(s3Env, "LENS_S3_BUCKET", "lens", "PRIVATE_S3_BUCKET", "private"), "lens", "media"},
		{"s3, the filesystem's variables are not read", with(s3Env, "LENS_STORAGE_DIR", "/data/lens", "PRIVATE_STORAGE_DIR", "/data/private"), "media", ""},
		{"filesystem, nothing named: the media directory", fsEnv, "/data/media", ""},
		{"filesystem, a private directory", with(fsEnv, "PRIVATE_STORAGE_DIR", "/data/private"), "/data/private", "/data/media"},
		{"filesystem, a Lens directory", with(fsEnv, "LENS_STORAGE_DIR", "/data/lens"), "/data/lens", "/data/media"},
		{"filesystem, both: the Lens directory wins", with(fsEnv, "LENS_STORAGE_DIR", "/data/lens", "PRIVATE_STORAGE_DIR", "/data/private"), "/data/lens", "/data/media"},
		{"filesystem, S3's variables are not read", with(fsEnv, "LENS_S3_BUCKET", "lens", "PRIVATE_S3_BUCKET", "private"), "/data/media", ""},
		{"no media store, a Lens bucket: nothing older to reach", map[string]string{"LENS_S3_BUCKET": "lens"}, "lens", ""},
		{"nothing configured", map[string]string{}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan := planFor(t, tc.env)
			if got := place(plan.Store); got != tc.want {
				t.Fatalf("recordings go to %q, want %q", got, tc.want)
			}
			before := ""
			if plan.Before != nil {
				before = place(*plan.Before)
			}
			if before != tc.wantBefore {
				t.Errorf("older recordings are looked for in %q, want %q", before, tc.wantBefore)
			}
			moved := tc.wantBefore != "" || tc.name == "no media store, a Lens bucket: nothing older to reach"
			if moved && (plan.Store.PublicURLBase != "" || plan.Store.PresignEndpoint != "") {
				t.Errorf("a store off the media store kept a public or presign address: %+v", plan.Store)
			}
			if !moved && tc.want != "" && plan.Store.PublicURLBase == "" {
				t.Errorf("the media store lost its address: %+v", plan.Store)
			}
			if plan.Warning != "" {
				t.Errorf("warned %q", plan.Warning)
			}
		})
	}
}

// Naming the media store as the Lens store used to read as a private store: no warning, and every recording still
// behind the public address. Production refuses to start; development says so and carries on
func TestLensStoreRefusesTheMediaStore(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"the media bucket":                 with(s3Env, "LENS_S3_BUCKET", "media"),
		"the media directory":              with(fsEnv, "LENS_STORAGE_DIR", "/data/media"),
		"a directory inside the media one": with(fsEnv, "LENS_STORAGE_DIR", "/data/media/lens"),
		"a directory around the media one": with(fsEnv, "LENS_STORAGE_DIR", "/data"),
	} {
		t.Run(name, func(t *testing.T) {
			prod := with(env, "APP_ENV", "production")
			if _, err := lensStoreConfig(func(k string) string { return prod[k] }); err == nil || !strings.Contains(err.Error(), "media store") {
				t.Fatalf("production: %v, want the boot refused", err)
			}
			dev := planFor(t, with(env, "APP_ENV", "development"))
			if dev.Warning == "" || dev.Before != nil || (dev.Store.Bucket == "" && dev.Store.Dir == "") {
				t.Errorf("development: %+v, want it running on what was named, with a warning", dev)
			}
		})
	}
	// The private store is held to the same rule by core's own check, in every environment
	bad := with(s3Env, "PRIVATE_S3_BUCKET", "media")
	if _, err := lensStoreConfig(func(k string) string { return bad[k] }); !errors.Is(err, objstore.ErrPrivateIsPublic) {
		t.Errorf("a private store that is the media store: %v, want ErrPrivateIsPublic", err)
	}
}

// Two stores on disk, the way wiring builds them once recordings have moved
func twoStores(t *testing.T) (movedStore, objstore.Storage, objstore.Storage) {
	t.Helper()
	root := t.TempDir()
	open := func(name string) objstore.Storage {
		s, err := objstore.New(context.Background(), objstore.Config{Driver: objstore.DriverFilesystem, Dir: filepath.Join(root, name)})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	private, media := open("private"), open("media")
	return movedStore{now: private, before: media}, private, media
}

func has(t *testing.T, s objstore.Storage, key string) bool {
	t.Helper()
	_, err := s.GetBytes(context.Background(), key)
	if err != nil && !errors.Is(err, objstore.ErrObjectNotFound) {
		t.Fatal(err)
	}
	return err == nil
}

// A recording made before the store moved is still in the media store, and the player still gets it
func TestLensReadsAnOlderRecordingFromTheMediaStore(t *testing.T) {
	ctx := context.Background()
	store, private, media := twoStores(t)
	if err := media.PutBytes(ctx, "lens/replay/old", []byte("before"), "application/octet-stream"); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetBytes(ctx, "lens/replay/old"); err != nil || string(got) != "before" {
		t.Fatalf("the older recording: %q, %v", got, err)
	}

	// What is written now goes to the private store and nowhere else
	if err := store.PutBytes(ctx, "lens/replay/new", []byte("after"), "application/octet-stream"); err != nil {
		t.Fatal(err)
	}
	if !has(t, private, "lens/replay/new") || has(t, media, "lens/replay/new") {
		t.Fatal("a new recording is not in the private store, or is in the media store")
	}
	if got, err := store.GetBytes(ctx, "lens/replay/new"); err != nil || string(got) != "after" {
		t.Errorf("the new recording: %q, %v", got, err)
	}
	// The same key in both: the store recordings are written to answers
	_ = private.PutBytes(ctx, "lens/replay/old", []byte("rewritten"), "application/octet-stream")
	if got, _ := store.GetBytes(ctx, "lens/replay/old"); string(got) != "rewritten" {
		t.Errorf("read %q, want the copy in the store recordings now go to", got)
	}
	if _, err := store.GetBytes(ctx, "lens/replay/never"); !errors.Is(err, objstore.ErrObjectNotFound) {
		t.Errorf("a key in neither store: %v, want ErrObjectNotFound", err)
	}
}

type downStore struct{ lensBlobs }

func (downStore) GetBytes(context.Context, string) ([]byte, error) {
	return nil, errors.New("dial tcp: refused")
}
func (downStore) Delete(context.Context, string) error { return errors.New("dial tcp: refused") }

// A store that is down is an error. Answering from the other one would show an older copy as if it were the recording
func TestLensDoesNotFallBackWhenItsStoreIsDown(t *testing.T) {
	ctx := context.Background()
	_, _, media := twoStores(t)
	_ = media.PutBytes(ctx, "k", []byte("older"), "application/octet-stream")
	store := movedStore{now: downStore{}, before: media}
	if got, err := store.GetBytes(ctx, "k"); err == nil {
		t.Fatalf("read %q from the media store while the Lens store was down", got)
	}
	// The delete still reaches the store that is up, and says the other failed
	if err := store.Delete(ctx, "k"); err == nil || has(t, media, "k") {
		t.Errorf("delete: %v, still in the media store: %v", err, has(t, media, "k"))
	}
}

// Retention deletes by key and cannot know which store a recording is in
func TestLensDeleteReachesBothStores(t *testing.T) {
	ctx := context.Background()
	store, private, media := twoStores(t)
	_ = media.PutBytes(ctx, "old", []byte("1"), "application/octet-stream")
	_ = private.PutBytes(ctx, "new", []byte("2"), "application/octet-stream")
	for _, key := range []string{"old", "new", "in-neither"} {
		if err := store.Delete(ctx, key); err != nil {
			t.Fatalf("delete %s: %v", key, err)
		}
	}
	if has(t, media, "old") || has(t, private, "new") {
		t.Error("a deleted recording is still in one of the stores")
	}
}
