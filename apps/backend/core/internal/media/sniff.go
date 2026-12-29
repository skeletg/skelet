package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"slices"

	"golang.org/x/image/webp"
)

// What an upload was declared as is whatever the client said. These read what it is

const (
	// How much of a file its type is told from
	sniffLen = 4096
	// How far into a picture its size is looked for. A header sits in the first kilobytes; a file that pads its way past this is
	// not read to the end to find one
	sizeProbeBytes = 8 << 20
	// How much of a JPEG's start is kept to read its orientation from: the EXIF segment comes straight after the first marker
	exifProbeBytes = 256 << 10
)

// An upload's bytes are not the type it was declared as. One error for every confirm, whichever package's rows it guards.
// Its text is what an admin reads beside the file in the dashboard, so it names the usual cause: a browser declares a
// file's type from its name, and a PNG saved as photo.jpg arrives declared a JPEG
var ErrTypeMismatch = errors.New("the file is not the type it was uploaded as - a picture saved under another format's extension is the usual cause")

// Review media is pictures and video. A PDF is a library type, not something a shopper attaches to a review
var ReviewMediaTypes = slices.Concat(AllowedImageMimeTypes, AllowedVideoMimeTypes)

// The still-picture brands of the ISO container HEIC, MP4 and QuickTime share
var heifBrands = []string{"heic", "heix", "hevc", "hevx", "heim", "heis", "hevm", "hevs", "mif1", "msf1"}

// A picture format in the same container that is not on the list of accepted types
var otherStillBrands = []string{"avif", "avis"}

// MatchesType reports whether a file's leading bytes are the type it was declared as. It knows the ten types the platform
// takes by presigned upload and answers false for any other, so a new type is refused until it is taught here
func MatchesType(declared string, head []byte) bool {
	switch declared {
	case "image/jpeg":
		return bytes.HasPrefix(head, []byte{0xFF, 0xD8, 0xFF})
	case "image/png":
		return bytes.HasPrefix(head, []byte("\x89PNG\r\n\x1a\n"))
	case "image/gif":
		return bytes.HasPrefix(head, []byte("GIF87a")) || bytes.HasPrefix(head, []byte("GIF89a"))
	case "image/webp":
		return len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP"
	case "image/heic", "image/heif":
		brands := ftypBrands(head)
		return len(brands) > 0 && !slices.Contains(otherStillBrands, brands[0]) &&
			slices.ContainsFunc(brands, func(b string) bool { return slices.Contains(heifBrands, b) })
	case "video/mp4":
		brands := ftypBrands(head)
		return len(brands) > 0 && !isStillBrand(brands[0])
	case "video/quicktime":
		if brands := ftypBrands(head); len(brands) > 0 {
			return !isStillBrand(brands[0])
		}
		// A QuickTime file from before the container had a type box opens with one of its own atoms
		return len(head) >= 8 && slices.Contains([]string{"moov", "mdat", "wide", "free", "skip"}, string(head[4:8]))
	case "video/webm":
		return bytes.HasPrefix(head, []byte{0x1A, 0x45, 0xDF, 0xA3})
	case "application/pdf":
		return bytes.Contains(head[:min(len(head), 1024)], []byte("%PDF-"))
	}
	return false
}

func isStillBrand(brand string) bool {
	return slices.Contains(heifBrands, brand) || slices.Contains(otherStillBrands, brand)
}

// The brands an ISO media file opens with, the major one first - nil when it does not open with a type box
func ftypBrands(head []byte) []string {
	if len(head) < 16 || string(head[4:8]) != "ftyp" {
		return nil
	}
	size := int64(binary.BigEndian.Uint32(head[:4]))
	if size < 16 || size%4 != 0 {
		return nil
	}
	end := int(min(size, int64(len(head))))
	brands := []string{string(head[8:12])}
	for at := 16; at+4 <= end; at += 4 {
		brands = append(brands, string(head[at:at+4]))
	}
	return brands
}

// CanMeasure reports whether ImageSize reads this type. HEIC and HEIF it does not, so their size is the client's word
func CanMeasure(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

// ImageSize reads a picture's width and height from its header, with the decoder of the type it was declared as. A JPEG's
// are swapped when its orientation says the picture is stored on its side: a phone's portrait photo is, and the size a
// browser reports for it - which is what clients have always sent - is the upright one
func ImageSize(r io.Reader, mime string) (width, height int, ok bool) {
	r = io.LimitReader(r, sizeProbeBytes)
	var (
		cfg      image.Config
		err      error
		sideways bool
	)
	switch mime {
	case "image/jpeg":
		start := &prefix{max: exifProbeBytes}
		cfg, err = jpeg.DecodeConfig(io.TeeReader(r, start))
		sideways = err == nil && jpegOrientation(start.b) >= 5
	case "image/png":
		cfg, err = png.DecodeConfig(r)
	case "image/gif":
		cfg, err = gif.DecodeConfig(r)
	case "image/webp":
		cfg, err = webp.DecodeConfig(r)
	default:
		return 0, 0, false
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	if sideways {
		return cfg.Height, cfg.Width, true
	}
	return cfg.Width, cfg.Height, true
}

// Keeps the first max bytes written to it and lets the rest go by
type prefix struct {
	b   []byte
	max int
}

func (p *prefix) Write(b []byte) (int, error) {
	if room := p.max - len(p.b); room > 0 {
		p.b = append(p.b, b[:min(room, len(b))]...)
	}
	return len(b), nil
}

// The EXIF orientation of a JPEG, 1 to 8, read from the segments before its picture data. 1, the upright one, when it has none
func jpegOrientation(b []byte) int {
	for at := 2; at+4 <= len(b); {
		if b[at] != 0xFF {
			return 1
		}
		marker := b[at+1]
		switch {
		case marker == 0xFF: // a fill byte
			at++
			continue
		case marker == 0xDA || marker == 0xD9: // the scan, or the end
			return 1
		case marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7): // markers that carry nothing
			at += 2
			continue
		}
		n := int(binary.BigEndian.Uint16(b[at+2 : at+4]))
		if n < 2 {
			return 1
		}
		if seg := b[at+4 : min(len(b), at+2+n)]; marker == 0xE1 && bytes.HasPrefix(seg, []byte("Exif\x00\x00")) {
			return tiffOrientation(seg[6:])
		}
		at += 2 + n
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(t[2:4]) != 42 {
		return 1
	}
	dir := int64(order.Uint32(t[4:8]))
	if dir < 8 || dir+2 > int64(len(t)) {
		return 1
	}
	entries := int64(order.Uint16(t[dir : dir+2]))
	for e := range entries {
		at := dir + 2 + e*12
		if at+12 > int64(len(t)) {
			return 1
		}
		if order.Uint16(t[at:at+2]) != 0x0112 {
			continue
		}
		v := int(order.Uint16(t[at+8 : at+10]))
		if order.Uint16(t[at+2:at+4]) == 4 { // written as a long by a few cameras
			v = int(order.Uint32(t[at+8 : at+12]))
		}
		if v >= 1 && v <= 8 {
			return v
		}
		return 1
	}
	return 1
}

// ExtensionsFor lists the filename extensions a type goes by, lower-case and without the dot. HEIC and HEIF are one
// container under two names, and a phone's file arrives as either
func ExtensionsFor(mime string) []string {
	switch mime {
	case "image/jpeg":
		return []string{"jpg", "jpeg"}
	case "image/png":
		return []string{"png"}
	case "image/webp":
		return []string{"webp"}
	case "image/gif":
		return []string{"gif"}
	case "image/heic":
		return []string{"heic", "heif"}
	case "image/heif":
		return []string{"heif", "heic"}
	case "video/mp4":
		return []string{"mp4", "m4v"}
	case "video/webm":
		return []string{"webm"}
	case "video/quicktime":
		return []string{"mov", "qt"}
	case "application/pdf":
		return []string{"pdf"}
	}
	return nil
}

// Where an uploaded object is read from - any of the stores
type ObjectReader interface {
	GetStream(ctx context.Context, key string) (io.ReadCloser, error)
}

// What an uploaded object's own bytes say about it
type Inspection struct {
	Width, Height int32
	// False for a type whose size can't be read from the file, and then the two above are zero
	Sized bool
}

// Inspect reads an uploaded object once, before it is marked ready. ErrTypeMismatch when its leading bytes are not the type
// it was declared as, or when it is declared a picture this can read and its header does not decode as one - a file that
// opens like a JPEG and is not one is not a JPEG. Any other error is the store's
func Inspect(ctx context.Context, st ObjectReader, key, declared string) (Inspection, error) {
	body, err := st.GetStream(ctx, key)
	if err != nil {
		return Inspection{}, fmt.Errorf("read uploaded object: %w", err)
	}
	defer body.Close()
	seen, _, err := InspectStream(body, declared)
	return seen, err
}

// InspectStream is Inspect for a caller that goes on to copy the file: it answers with a reader of the whole of it, the
// bytes that were checked first. A file checked in one read and copied in another can be a different file by the second,
// for as long as its signed upload URL lasts; read through this, what is copied is what was checked
// It holds what the check consumed, which is a picture's header - a few kilobytes, and never more than the size probe
func InspectStream(body io.Reader, declared string) (Inspection, io.Reader, error) {
	head := make([]byte, sniffLen)
	n, err := io.ReadFull(body, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return Inspection{}, nil, fmt.Errorf("read uploaded object: %w", err)
	}
	head = head[:n]
	if !MatchesType(declared, head) {
		return Inspection{}, nil, ErrTypeMismatch
	}
	if !CanMeasure(declared) {
		return Inspection{}, io.MultiReader(bytes.NewReader(head), body), nil
	}
	var past bytes.Buffer
	counted := &countingReader{r: body}
	w, h, ok := ImageSize(io.MultiReader(bytes.NewReader(head), io.TeeReader(counted, &past)), declared)
	if !ok {
		// A store that failed mid-read is not a verdict on the file
		if counted.err != nil && !errors.Is(counted.err, io.EOF) {
			return Inspection{}, nil, fmt.Errorf("read uploaded object: %w", counted.err)
		}
		return Inspection{}, nil, ErrTypeMismatch
	}
	whole := io.MultiReader(bytes.NewReader(head), &past, body)
	return Inspection{Width: int32(w), Height: int32(h), Sized: true}, whole, nil
}

// Remembers the error a read ended on, which a decoder folds into its own
type countingReader struct {
	r   io.Reader
	err error
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	if err != nil {
		c.err = err
	}
	return n, err
}
