package printer_test

import (
	"bytes"
	"context"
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
