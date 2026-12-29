package webform

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A store that signs anything, and says whether it is the kind that serves what it holds
type signingStore struct {
	public bool
	signed []string // the type each URL was signed for
}

func (s *signingStore) PresignUpload(_ context.Context, _, contentType string, _ int64, _ time.Duration) (string, error) {
	s.signed = append(s.signed, contentType)
	return "https://upload.test", nil
}
func (s *signingStore) Head(context.Context, string) (int64, string, error) { return 0, "", nil }
func (s *signingStore) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, errors.New("unused")
}
func (s *signingStore) MaxUploadBytes() int64                { return 1 << 20 }
func (s *signingStore) Public() bool                         { return s.public }
func (s *signingStore) Delete(context.Context, string) error { return nil }

type pendingForms struct {
	Repository
	form    Form
	pending []string
}

func (p *pendingForms) Get(context.Context, uuid.UUID) (Form, error) { return p.form, nil }
func (p *pendingForms) AddPendingUpload(_ context.Context, key string) error {
	p.pending = append(p.pending, key)
	return nil
}

func presignFixture(public bool, field Field) (*Service, *signingStore, *pendingForms) {
	field.Key, field.Type = "cv", FieldFile
	repo := &pendingForms{form: Form{ID: uuid.New(), ChannelID: uuid.New(), Status: StatusActive, Fields: []Field{field}}}
	store := &signingStore{public: public}
	svc := New(repo, formsOn{})
	svc.SetDeps(nil, store)
	return svc, store, repo
}

func (p *pendingForms) presign(svc *Service, contentType string) (string, error) {
	_, key, err := svc.PresignUpload(context.Background(), p.form.ID, p.form.ChannelID, "cv", "cv.pdf", contentType, 100)
	return key, err
}

// A field's accepted types were only held to at submit - after the file, whatever it was, was already stored
func TestPresignRefusesATypeOutsideTheFieldsList(t *testing.T) {
	svc, store, repo := presignFixture(false, Field{AcceptMimes: []string{"application/pdf", "image/*"}})

	for _, refused := range []string{"text/html", "application/zip", "", "video/mp4"} {
		if _, err := repo.presign(svc, refused); !errors.Is(err, ErrInvalidSubmission) || !strings.Contains(err.Error(), "file type is not allowed") {
			t.Errorf("%q on a field that takes PDFs and pictures: %v, want it refused as the wrong type", refused, err)
		}
	}
	if len(store.signed) != 0 || len(repo.pending) != 0 {
		t.Fatalf("a refused upload was signed %d times and recorded %d times", len(store.signed), len(repo.pending))
	}
	for _, taken := range []string{"application/pdf", "image/png", "Image/JPEG"} {
		if _, err := repo.presign(svc, taken); err != nil {
			t.Errorf("%q on a field that takes PDFs and pictures: %v", taken, err)
		}
	}
	if len(store.signed) != 3 {
		t.Errorf("%d uploads signed, want the three the field takes", len(store.signed))
	}
}

// With no private store, form uploads share the media store, which serves what it holds as the type it was sent as. An
// anonymous visitor's "text/html" there is a page of theirs at the shop's media address
func TestPresignRefusesATypeABrowserRunsWhereUploadsAreServed(t *testing.T) {
	svc, store, repo := presignFixture(true, Field{})

	for _, active := range []string{
		"text/html", "TEXT/HTML; charset=utf-8", "application/xhtml+xml", "image/svg+xml", "text/xml", "application/xml",
		"application/rss+xml", "text/javascript", "application/javascript", "application/x-javascript", "application/ecmascript", "",
	} {
		if _, err := repo.presign(svc, active); !errors.Is(err, ErrInvalidSubmission) {
			t.Errorf("%q into a store that serves it: %v, want it refused", active, err)
		}
	}
	if len(store.signed) != 0 {
		t.Fatalf("signed for %v", store.signed)
	}
	for _, inert := range []string{"application/pdf", "text/plain", "application/zip", "image/png", "application/octet-stream"} {
		if _, err := repo.presign(svc, inert); err != nil {
			t.Errorf("%q: %v, want it signed", inert, err)
		}
	}
}

// In a private store nothing is served: a file is only ever downloaded, as an attachment, by an admin. What a field
// without a list takes there is what it took before
func TestPresignTakesAnyTypeIntoAPrivateStore(t *testing.T) {
	svc, store, repo := presignFixture(false, Field{})
	for _, any := range []string{"text/html", "image/svg+xml", "application/pdf", ""} {
		if _, err := repo.presign(svc, any); err != nil {
			t.Errorf("%q into a private store: %v, want it signed as before", any, err)
		}
	}
	if len(store.signed) != 4 {
		t.Errorf("%d uploads signed, want all four", len(store.signed))
	}
}

// The upload is on record from the moment it is signed: the row is all the sweep of abandoned uploads has to go on
func TestASignedUploadIsRecordedAsPending(t *testing.T) {
	svc, _, repo := presignFixture(false, Field{})
	key, err := repo.presign(svc, "application/pdf")
	if err != nil {
		t.Fatal(err)
	}
	if len(repo.pending) != 1 || repo.pending[0] != key || !strings.HasPrefix(key, uploadPrefix(repo.form.ID, "cv")) {
		t.Errorf("recorded %v for the upload signed at %q", repo.pending, key)
	}
}
