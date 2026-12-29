package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/skeletg/skelet/apps/backend/core/internal/media/mediatest"
)

// The types one container can't tell apart: a file of the first is taken for the second too
var sameFamily = map[string][]string{
	"image/heic":      {"image/heif"},
	"image/heif":      {"image/heic"},
	"video/mp4":       {"video/quicktime"},
	"video/quicktime": {"video/mp4"},
}

func TestMatchesType(t *testing.T) {
	samples := mediatest.All()
	if len(samples) != len(AllowedImageMimeTypes)+len(AllowedVideoMimeTypes)+1 {
		t.Fatalf("%d samples for the types the platform takes - one is missing", len(samples))
	}
	for is, file := range samples {
		for declared := range samples {
			want := declared == is || slices.Contains(sameFamily[is], declared)
			if got := MatchesType(declared, file); got != want {
				t.Errorf("a real %s declared as %s: matches = %v, want %v", is, declared, got, want)
			}
		}
	}
	for what, file := range mediatest.Impostors() {
		for declared := range samples {
			if MatchesType(declared, file) {
				t.Errorf("%s was taken for %s", what, declared)
			}
		}
	}
	// A type nobody taught this is refused whatever the bytes
	for _, declared := range []string{"", "image/svg+xml", "text/html", "image/avif", "application/octet-stream"} {
		for is, file := range samples {
			if MatchesType(declared, file) {
				t.Errorf("a real %s was accepted as %q", is, declared)
			}
		}
	}
}

func TestMatchesTypeOnTheEdges(t *testing.T) {
	for name, tc := range map[string]struct {
		declared string
		head     []byte
		want     bool
	}{
		"an AVIF is not a HEIC, though it lists the shared brand": {"image/heic", mediatest.AVIF(), false},
		"an AVIF is not a video":                                  {"video/mp4", mediatest.AVIF(), false},
		"a HEIC is not a QuickTime film":                          {"video/quicktime", mediatest.HEIC(), false},
		"a QuickTime file older than the type box":                {"video/quicktime", []byte("\x00\x00\x00\x08wide\x00\x00\x10\x00mdat"), true},
		"which is not an MP4":                                     {"video/mp4", []byte("\x00\x00\x00\x08wide\x00\x00\x10\x00mdat"), false},
		"a type box cut short":                                    {"video/mp4", []byte("\x00\x00\x00\x20ftypis"), false},
		"a type box of an impossible size":                        {"video/mp4", []byte("\x00\x00\x00\x03ftypisom\x00\x00\x00\x00"), false},
		"a PDF behind a little junk":                              {"application/pdf", append(bytes.Repeat([]byte{' '}, 1000), "%PDF-1.4"...), true},
		"a PDF marker too far in to be the header":                {"application/pdf", append(bytes.Repeat([]byte{' '}, 1024), "%PDF-1.4"...), false},
		"the three bytes a JPEG opens with, and nothing else":     {"image/jpeg", []byte{0xFF, 0xD8, 0xFF}, true},
		"two of them":                                             {"image/jpeg", []byte{0xFF, 0xD8}, false},
		"a GIF from 1987":                                         {"image/gif", []byte("GIF87a\x01\x00\x01\x00"), true},
		"a RIFF file that is sound, not a picture":                {"image/webp", []byte("RIFF\x24\x00\x00\x00WAVEfmt "), false},
	} {
		if got := MatchesType(tc.declared, tc.head); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestImageSize(t *testing.T) {
	for name, tc := range map[string]struct {
		mime string
		file []byte
		w, h int
	}{
		"jpeg": {"image/jpeg", mediatest.JPEG(40, 30), 40, 30},
		"png":  {"image/png", mediatest.PNG(40, 30), 40, 30},
		"gif":  {"image/gif", mediatest.GIF(40, 30), 40, 30},
		"webp": {"image/webp", mediatest.WebP(4000, 3000), 4000, 3000},
	} {
		w, h, ok := ImageSize(bytes.NewReader(tc.file), tc.mime)
		if !ok || w != tc.w || h != tc.h {
			t.Errorf("%s: %dx%d ok=%v, want %dx%d", name, w, h, ok, tc.w, tc.h)
		}
	}
	for name, tc := range map[string]struct {
		mime string
		file []byte
	}{
		"a type it doesn't read":                 {"image/heic", mediatest.HEIC()},
		"a PNG read as a JPEG":                   {"image/jpeg", mediatest.PNG(4, 4)},
		"a JPEG's first bytes with a page after": {"image/jpeg", append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, "<script>alert(1)</script>"...)},
		"a PNG cut off inside its header":        {"image/png", mediatest.PNG(4, 4)[:20]},
		"nothing":                                {"image/gif", nil},
	} {
		if w, h, ok := ImageSize(bytes.NewReader(tc.file), tc.mime); ok {
			t.Errorf("%s: measured %dx%d", name, w, h)
		}
	}
}

// A phone held upright stores the picture on its side and says so. The size recorded is the one the picture is shown at
func TestImageSizeHonoursOrientation(t *testing.T) {
	for orientation := 1; orientation <= 8; orientation++ {
		w, h, ok := ImageSize(bytes.NewReader(mediatest.JPEGOriented(40, 30, orientation)), "image/jpeg")
		wantW, wantH := 40, 30
		if orientation >= 5 {
			wantW, wantH = 30, 40
		}
		if !ok || w != wantW || h != wantH {
			t.Errorf("orientation %d: %dx%d ok=%v, want %dx%d", orientation, w, h, ok, wantW, wantH)
		}
	}
	// A block that is not one, or a value outside the eight, leaves the picture as stored
	for name, file := range map[string][]byte{
		"no such orientation":  mediatest.JPEGOriented(40, 30, 9),
		"a block cut short":    append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, 10, 'E', 'x', 'i', 'f', 0, 0, 'M', 'M'}, mediatest.JPEG(40, 30)[2:]...),
		"a block of something": append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, 8, 'h', 't', 't', 'p', ':', '/'}, mediatest.JPEG(40, 30)[2:]...),
	} {
		if w, h, ok := ImageSize(bytes.NewReader(file), "image/jpeg"); !ok || w != 40 || h != 30 {
			t.Errorf("%s: %dx%d ok=%v, want 40x30", name, w, h, ok)
		}
	}
}

func TestExtensionsFor(t *testing.T) {
	for mime := range mediatest.All() {
		exts := ExtensionsFor(mime)
		if len(exts) == 0 {
			t.Errorf("%s has no extension", mime)
		}
		// The key a file is stored under ends in one of the type's own extensions. The library builds a PDF's itself
		if canonical := ExtensionForMime(mime); canonical != "" && !slices.Contains(exts, canonical[1:]) {
			t.Errorf("%s is stored as %s, which is not among %v", mime, canonical, exts)
		}
	}
	if ExtensionsFor("text/html") != nil {
		t.Error("a type the platform doesn't take has extensions")
	}
	if slices.Contains(ReviewMediaTypes, "application/pdf") || len(ReviewMediaTypes) != 9 {
		t.Errorf("review media types = %v, want the six pictures and three videos", ReviewMediaTypes)
	}
}

// A caller that copies the file reads all of it back, whatever the check consumed on the way
func TestInspectStreamHandsBackTheWholeFile(t *testing.T) {
	big := mediatest.JPEG(8, 6)
	padded := append([]byte{}, big[:2]...)
	for range 3 { // three 64 KiB segments before the picture's header, as a phone's depth map or a long colour profile is
		padded = append(padded, 0xFF, 0xE2, 0xFF, 0xFF)
		padded = append(padded, make([]byte, 0xFFFD)...)
	}
	padded = append(padded, big[2:]...)
	padded = append(padded, bytes.Repeat([]byte("trailing picture data "), 4000)...)

	files := mediatest.All()
	files["a JPEG whose header sits 192 KiB in"] = padded
	for what, file := range files {
		declared := what
		if _, known := mediatest.All()[what]; !known {
			declared = "image/jpeg"
		}
		_, whole, err := InspectStream(iotest(file), declared)
		if err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		got, err := io.ReadAll(whole)
		if err != nil || !bytes.Equal(got, file) {
			t.Errorf("%s: read back %d bytes (%v), want the file's own %d", what, len(got), err, len(file))
		}
	}
	if _, whole, err := InspectStream(bytes.NewReader([]byte("<html>")), "image/png"); !errors.Is(err, ErrTypeMismatch) || whole != nil {
		t.Errorf("a page as a PNG: %v, with a reader = %v - want a mismatch and nothing to copy", err, whole != nil)
	}
}

// Hands bytes over a few at a time, as a network read does
func iotest(b []byte) io.Reader { return &trickle{r: bytes.NewReader(b)} }

type trickle struct{ r io.Reader }

func (t *trickle) Read(p []byte) (int, error) { return t.r.Read(p[:min(len(p), 1000)]) }

type oneObject struct {
	body  []byte
	err   error
	reads int
}

func (o *oneObject) GetStream(context.Context, string) (io.ReadCloser, error) {
	o.reads++
	if o.err != nil {
		return nil, o.err
	}
	return io.NopCloser(bytes.NewReader(o.body)), nil
}

type brokenAfter struct {
	r    io.Reader
	left int
}

func (b *brokenAfter) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, errors.New("connection reset")
	}
	n, err := b.r.Read(p[:min(len(p), b.left)])
	b.left -= n
	return n, err
}

type breakingObject struct{ body []byte }

func (o breakingObject) GetStream(context.Context, string) (io.ReadCloser, error) {
	return io.NopCloser(&brokenAfter{r: bytes.NewReader(o.body), left: sniffLen}), nil
}

func TestInspect(t *testing.T) {
	ctx := context.Background()
	for mime, file := range mediatest.All() {
		st := &oneObject{body: file}
		got, err := Inspect(ctx, st, "k", mime)
		if err != nil {
			t.Errorf("a real %s: %v", mime, err)
			continue
		}
		if st.reads != 1 {
			t.Errorf("%s was fetched %d times, want once", mime, st.reads)
		}
		if want := CanMeasure(mime); got.Sized != want || (want && (got.Width != 8 || got.Height != 6)) {
			t.Errorf("%s: %+v, want sized=%v at 8x6", mime, got, want)
		}
	}
	for what, file := range mediatest.Impostors() {
		if _, err := Inspect(ctx, &oneObject{body: file}, "k", "image/jpeg"); !errors.Is(err, ErrTypeMismatch) {
			t.Errorf("%s as a JPEG: %v, want ErrTypeMismatch", what, err)
		}
	}
	// It opens like a JPEG and is not one
	disguised := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, "<script>alert(document.domain)</script>"...)
	if _, err := Inspect(ctx, &oneObject{body: disguised}, "k", "image/jpeg"); !errors.Is(err, ErrTypeMismatch) {
		t.Errorf("a page behind a JPEG's first bytes: %v, want ErrTypeMismatch", err)
	}
	// A store that fails is not a verdict on the file: nothing may be deleted on the strength of it
	down := errors.New("store down")
	if _, err := Inspect(ctx, &oneObject{err: down}, "k", "image/jpeg"); !errors.Is(err, down) || errors.Is(err, ErrTypeMismatch) {
		t.Errorf("a store that can't be read: %v, want its own error", err)
	}
	big := mediatest.JPEGOriented(40, 30, 1)
	padded := append(append([]byte{}, big[:2]...), append(bytes.Repeat([]byte{0xFF, 0xE2, 0xFF, 0xFF}, 1), make([]byte, 0xFFFD)...)...)
	padded = append(padded, big[2:]...)
	if _, err := Inspect(ctx, breakingObject{body: padded}, "k", "image/jpeg"); err == nil || errors.Is(err, ErrTypeMismatch) {
		t.Errorf("a read that broke before the header ended: %v, want the store's error", err)
	}
	if got, err := Inspect(ctx, &oneObject{body: padded}, "k", "image/jpeg"); err != nil || got.Width != 40 || got.Height != 30 {
		t.Errorf("a JPEG whose header sits past the first block: %+v %v, want 40x30", got, err)
	}
}
