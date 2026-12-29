package printer_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"slices"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

func encoded(t *testing.T, side int, encode func(*bytes.Buffer, image.Image) error) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := encode(&b, image.NewGray(image.Rect(0, 0, side, side))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func refusedAs(err error, reason string) bool {
	var invalid *printer.ValidationError
	return errors.As(err, &invalid) && slices.Equal(invalid.Fields, []printer.FieldError{{Field: "file", Reason: reason}})
}

func TestSetPhotoChecksTheContent(t *testing.T) {
	ctx := context.Background()
	registry := newRegistry(t, fakeProvider{}, "", "online")
	encodePNG := func(b *bytes.Buffer, m image.Image) error { return png.Encode(b, m) }
	jpg := encoded(t, 8, func(b *bytes.Buffer, m image.Image) error { return jpeg.Encode(b, m, nil) })
	pngImage := encoded(t, 8, encodePNG)
	gifImage := encoded(t, 8, func(b *bytes.Buffer, m image.Image) error { return gif.Encode(b, m, nil) })
	webp := []byte("RIFF\x1a\x00\x00\x00WEBPVP8L\x0d\x00\x00\x00\x2f\x00\x00\x00\x10\x07\x10\x11\x11\x88\x88\xfe\x07\x00")
	padded := func(size int) []byte { return append(bytes.Clone(jpg), make([]byte, size-len(jpg))...) }

	for _, test := range []struct {
		name     string
		data     []byte
		wantType string // "" when the file is refused
	}{
		{"jpeg", jpg, "image/jpeg"},
		{"png", pngImage, "image/png"},
		{"webp", webp, "image/webp"},
		{"exactly the limit", padded(printer.MaxPhotoBytes), "image/jpeg"},
		{"empty", nil, ""},
		{"text", []byte("not an image"), ""},
		{"page", []byte("<html><script>alert(1)</script></html>"), ""},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), ""},
		{"gif", gifImage, ""},
		{"pdf", []byte("%PDF-1.7\n"), ""},
	} {
		version, err := registry.SetPhoto(ctx, "id-online", test.data)
		if test.wantType == "" {
			if !refusedAs(err, printer.ReasonUnsupportedImage) {
				t.Errorf("%s: err = %v, want unsupported_image", test.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", test.name, err)
			continue
		}
		got, err := registry.Photo(ctx, "id-online")
		if err != nil || got.ContentType != test.wantType || got.Version != version || !bytes.Equal(got.Data, test.data) {
			t.Errorf("%s: photo = %s %s (%d bytes), %v", test.name, got.ContentType, got.Version, len(got.Data), err)
		}
	}

	// A file cut at any point does not replace the photo saved last.
	saved, err := registry.Photo(ctx, "id-online")
	if err != nil {
		t.Fatal(err)
	}
	for name, whole := range map[string][]byte{"jpeg": jpg, "png": pngImage, "webp": webp} {
		for size := range whole {
			_, err := registry.SetPhoto(ctx, "id-online", whole[:size])
			if !refusedAs(err, printer.ReasonUnsupportedImage) {
				t.Errorf("%s cut at %d of %d bytes: err = %v, want unsupported_image", name, size, len(whole), err)
			}
		}
	}
	if _, err := registry.SetPhoto(ctx, "id-online", encoded(t, 5001, encodePNG)); !refusedAs(err, printer.ReasonTooManyPixels) {
		t.Errorf("small file with 25 megapixels: err = %v, want too_many_pixels", err)
	}
	if got, err := registry.Photo(ctx, "id-online"); err != nil || got.Version != saved.Version || !bytes.Equal(got.Data, saved.Data) {
		t.Errorf("a refused photo replaced the saved one: %v", err)
	}

	if _, err := registry.SetPhoto(ctx, "id-online", padded(printer.MaxPhotoBytes+1)); !errors.Is(err, printer.ErrPhotoTooLarge) {
		t.Errorf("over the limit: err = %v, want ErrPhotoTooLarge", err)
	}
}

// riff makes a file of chunks with the right sizes.
func riff(chunks ...[]byte) []byte {
	body := append([]byte("WEBP"), bytes.Join(chunks, nil)...)
	return chunk("RIFF", body)
}

func chunk(name string, content []byte) []byte {
	b := binary.LittleEndian.AppendUint32([]byte(name), uint32(len(content)))
	b = append(b, content...)
	return append(b, make([]byte, len(content)%2)...)
}

func canvas(width, height int) []byte {
	b := binary.LittleEndian.AppendUint32(make([]byte, 4), uint32(width-1))[:7]
	return chunk("VP8X", binary.LittleEndian.AppendUint32(b, uint32(height-1))[:10])
}

func lossy(width, height int) []byte {
	b := binary.LittleEndian.AppendUint16([]byte("\x10\x00\x00\x9d\x01\x2a"), uint16(width))
	return chunk("VP8 ", append(binary.LittleEndian.AppendUint16(b, uint16(height)), "data"...))
}

func lossless(width, height int) []byte {
	b := binary.LittleEndian.AppendUint32([]byte{0x2f}, uint32(width-1|(height-1)<<14))
	return chunk("VP8L", append(b, "data"...))
}

func TestSetPhotoChecksWebP(t *testing.T) {
	ctx := context.Background()
	registry := newRegistry(t, fakeProvider{}, "", "online")
	profile := chunk("ICCP", []byte("odd"))

	for _, test := range []struct {
		name   string
		data   []byte
		reason string // "" when the file is accepted
	}{
		{"lossy", riff(lossy(5000, 5000)), ""},
		{"lossless", riff(lossless(5000, 5000)), ""},
		{"extended", riff(canvas(5000, 5000), profile, lossy(5000, 5000)), ""},
		{"lossy, too many pixels", riff(lossy(5000, 5001)), printer.ReasonTooManyPixels},
		{"lossless, too many pixels", riff(lossless(5001, 5000)), printer.ReasonTooManyPixels},
		{"canvas with too many pixels", riff(canvas(5000, 5001), lossy(1, 1)), printer.ReasonTooManyPixels},
		{"largest canvas", riff(canvas(1<<24, 1<<24), lossy(1, 1)), printer.ReasonTooManyPixels},
		{"image larger than its canvas", riff(canvas(1, 1), lossy(5001, 5000)), printer.ReasonTooManyPixels},
		{"no image", riff(canvas(1, 1), profile), printer.ReasonUnsupportedImage},
		{"image without a size", riff(lossy(0, 1)), printer.ReasonUnsupportedImage},
		{"image without its start code", riff(chunk("VP8 ", bytes.Repeat([]byte{1}, 20))), printer.ReasonUnsupportedImage},
		{"incomplete chunk after the image", riff(lossy(1, 1), []byte("EXIF")), printer.ReasonUnsupportedImage},
		{"animated", riff(canvas(1, 1), chunk("ANMF", append(make([]byte, 16), lossy(1, 1)...))), printer.ReasonUnsupportedImage},
	} {
		_, err := registry.SetPhoto(ctx, "id-online", test.data)
		if test.reason == "" && err != nil || test.reason != "" && !refusedAs(err, test.reason) {
			t.Errorf("%s: err = %v, want %q", test.name, err, test.reason)
		}
	}

	// A file cut at any point does not replace the photo saved last, not even when
	// its header has the size of what is left.
	saved, err := registry.Photo(ctx, "id-online")
	if err != nil {
		t.Fatal(err)
	}
	whole := saved.Data
	for size := 8; size < len(whole); size++ {
		cut := bytes.Clone(whole[:size])
		binary.LittleEndian.PutUint32(cut[4:], uint32(size-8))
		if _, err := registry.SetPhoto(ctx, "id-online", cut); !refusedAs(err, printer.ReasonUnsupportedImage) {
			t.Errorf("cut at %d of %d bytes: err = %v, want unsupported_image", size, len(whole), err)
		}
	}
	if got, err := registry.Photo(ctx, "id-online"); err != nil || got.Version != saved.Version || !bytes.Equal(got.Data, whole) {
		t.Errorf("a refused photo replaced the saved one: %v", err)
	}
}
