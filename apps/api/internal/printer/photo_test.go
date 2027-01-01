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
	"math/rand/v2"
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
	return chunk("RIFF", append([]byte("WEBP"), bytes.Join(chunks, nil)...))
}

func chunk(name string, content []byte) []byte {
	b := binary.LittleEndian.AppendUint32([]byte(name), uint32(len(content)))
	b = append(b, content...)
	return append(b, make([]byte, len(content)%2)...)
}

// Features of vp8x.
const (
	animation = 0x02
	xmp       = 0x04
	exif      = 0x08
	alpha     = 0x10
	icc       = 0x20
)

func vp8x(features byte, width, height int) []byte {
	b := binary.LittleEndian.AppendUint32([]byte{features, 0, 0, 0}, uint32(width-1))[:7]
	return chunk("VP8X", binary.LittleEndian.AppendUint32(b, uint32(height-1))[:10])
}

func lossy(width, height int, data string) []byte {
	const visibleKeyFrame, firstPart = 0x10, 1
	b := []byte{visibleKeyFrame | firstPart<<5, 0, 0, 0x9d, 0x01, 0x2a}
	b = binary.LittleEndian.AppendUint16(b, uint16(width))
	return chunk("VP8 ", append(binary.LittleEndian.AppendUint16(b, uint16(height)), data...))
}

func lossless(width, height int, data string) []byte {
	b := binary.LittleEndian.AppendUint32([]byte{0x2f}, uint32(width-1|(height-1)<<14))
	return chunk("VP8L", append(b, data...))
}

// with changes one byte of the content of a chunk.
func with(chunk []byte, at int, value byte) []byte {
	changed := bytes.Clone(chunk)
	changed[len("VP8X")+4+at] = value
	return changed
}

func TestSetPhotoChecksWebP(t *testing.T) {
	ctx := context.Background()
	registry := newRegistry(t, fakeProvider{}, "", "online")
	profile, camera := chunk("ICCP", []byte("odd")), chunk("EXIF", []byte("even"))
	other := chunk("C2PA", []byte("any"))
	image, plain := lossy(3, 3, "data"), vp8x(0, 3, 3)
	raw := func(size int) []byte { return chunk("ALPH", make([]byte, 1+size)) }

	for reason, files := range map[string]map[string][]byte{
		"": {
			"lossy":                         riff(lossy(5000, 5000, "data")),
			"lossless":                      riff(lossless(5000, 5000, "data")),
			"extended":                      riff(vp8x(0, 5000, 5000), lossy(5000, 5000, "data")),
			"raw transparency":              riff(vp8x(alpha, 3, 3), raw(9), image),
			"lossless with transparency":    riff(vp8x(alpha, 3, 3), lossless(3, 3, "data")),
			"reserved bits":                 riff(with(plain, 3, 0xff), image),
			"chunks that are not announced": riff(plain, other, profile, image, camera, camera, other),
		},
		printer.ReasonTooManyPixels: {
			"lossy":    riff(lossy(5000, 5001, "data")),
			"lossless": riff(lossless(5001, 5000, "data")),
			"largest":  riff(lossless(1<<14, 1<<14, "data")),
			"extended": riff(vp8x(0, 5000, 5001), lossy(5000, 5001, "data")),
		},
		printer.ReasonUnsupportedImage: {
			"no chunks":                      riff(),
			"other chunk first":              riff(other, image),
			"data after the file":            append(riff(plain, image), camera...),
			"simple file with another chunk": riff(image, camera),
			"no image":                       riff(plain, other),
			"two images":                     riff(plain, image, lossless(3, 3, "data")),
			"two headers":                    riff(plain, plain, image),
			"short header":                   riff(chunk("VP8X", plain[8:16]), image),
			"long header":                    riff(chunk("VP8X", append(bytes.Clone(plain[8:]), 0, 0)), image),
			"canvas of another width":        riff(vp8x(0, 4, 3), image),
			"canvas of another height":       riff(vp8x(0, 3, 4), image),
			"animated":                       riff(vp8x(animation, 3, 3), chunk("ANMF", append(make([]byte, 16), image...))),
			"animation in a still image":     riff(plain, chunk("ANIM", make([]byte, 6)), image),
			"empty frame in a still image":   riff(plain, chunk("ANMF", nil), image),
			"unknown feature, first bit":     riff(vp8x(0x01, 3, 3), image),
			"unknown feature, seventh bit":   riff(vp8x(0x40, 3, 3), image),
			"unknown feature, last bit":      riff(vp8x(0x80, 3, 3), image),
			"animated with an image":         riff(vp8x(animation, 3, 3), image),
			"color profile after the image":  riff(vp8x(icc, 3, 3), image, profile),
			"transparency after the image":   riff(vp8x(alpha, 3, 3), image, raw(9)),
			"transparency not next to image": riff(vp8x(alpha, 3, 3), raw(9), other, image),
			"two transparencies":             riff(vp8x(alpha, 3, 3), raw(9), raw(9), image),
			"transparency of a lossless":     riff(vp8x(alpha, 3, 3), raw(9), lossless(3, 3, "data")),
			"short raw transparency":         riff(vp8x(alpha, 3, 3), raw(8), image),
			"empty transparency":             riff(vp8x(alpha, 3, 3), with(raw(0), 0, 1), image),
			"unknown transparency":           riff(vp8x(alpha, 3, 3), with(raw(9), 0, 2), image),
			"lossy, not a key frame":         riff(with(image, 0, 0x31)),
			"lossy, unknown profile":         riff(with(image, 0, 0x38)),
			"lossy, not visible":             riff(with(image, 0, 0x20)),
			"lossy, empty first part":        riff(with(image, 0, 0x10)),
			"lossy, only the first part":     riff(lossy(3, 3, "d")),
			"lossy, wrong start code":        riff(with(image, 3, 0)),
			"lossy, no width":                riff(lossy(0, 3, "data")),
			"lossy, no height":               riff(lossy(3, 0, "data")),
			"lossless, wrong signature":      riff(with(lossless(3, 3, "data"), 0, 0)),
			"lossless, unknown version":      riff(with(lossless(3, 3, "data"), 4, 0x20)),
			"lossless, only the header":      riff(lossless(3, 3, "")),
		},
	} {
		for name, data := range files {
			_, err := registry.SetPhoto(ctx, "id-online", data)
			if reason == "" && err != nil || reason != "" && !refusedAs(err, reason) {
				t.Errorf("%s: err = %v, want %q", name, err, reason)
			}
		}
	}
}

// Any still WebP is accepted. It is refused with a part of an animation, and
// without its end, one of its chunks or a zero that fills a chunk, also when its
// header has the size of what is left.
func TestSetPhotoRefusesIncompleteWebP(t *testing.T) {
	ctx := context.Background()
	registry := newRegistry(t, fakeProvider{}, "", "online")
	refused := func(data []byte, saved, change string, at int) {
		if _, err := registry.SetPhoto(ctx, "id-online", data); !refusedAs(err, printer.ReasonUnsupportedImage) {
			t.Errorf("%s at %d of %q: err = %v, want unsupported_image", change, at, saved, err)
		}
	}
	for seed := range uint64(100) {
		chunks := randomWebP(rand.New(rand.NewPCG(seed, 0)))
		whole := riff(chunks...)
		version, err := registry.SetPhoto(ctx, "id-online", whole)
		if err != nil {
			t.Errorf("%q: %v", whole, err)
			continue
		}

		for size := range whole {
			refused(whole[:size], string(whole), "cut", size)
			if size >= 8 {
				refused(withFileSize(whole[:size]), string(whole), "cut with a new size", size)
			}
		}
		end := len("RIFF....WEBP")
		for i, c := range chunks {
			end += len(c)
			for _, name := range []string{"ANIM", "ANMF"} {
				refused(riff(slices.Insert(slices.Clone(chunks), i+1, chunk(name, nil))...), string(whole), name, i+1)
			}
			if string(c[:4]) != "C2PA" {
				refused(riff(slices.Delete(slices.Clone(chunks), i, i+1)...), string(whole), "no chunk", i)
			}
			if size := binary.LittleEndian.Uint32(c[4:]); size%2 == 1 {
				refused(withFileSize(slices.Delete(bytes.Clone(whole), end-1, end)), string(whole), "no zero", end)
				filled := bytes.Clone(whole)
				filled[end-1] = 1
				refused(filled, string(whole), "one for zero", end)
			}
		}

		if got, err := registry.Photo(ctx, "id-online"); err != nil || got.Version != version || !bytes.Equal(got.Data, whole) {
			t.Fatalf("a refused photo replaced %q: %v", whole, err)
		}
	}
}

func withFileSize(data []byte) []byte {
	changed := bytes.Clone(data)
	binary.LittleEndian.PutUint32(changed[4:], uint32(len(data)-8))
	return changed
}

// randomWebP returns the chunks of a still image, with parts of any size. Only a
// C2PA chunk is not needed; it is never the last one.
func randomWebP(rnd *rand.Rand) [][]byte {
	data := func() string { return "some data"[:2+rnd.IntN(8)] }
	width, height := 1+rnd.IntN(9), 1+rnd.IntN(9)
	isLossy := rnd.IntN(2) == 0
	image := lossless(width, height, data())
	if isLossy {
		image = lossy(width, height, data())
	}

	var features byte
	var chunks [][]byte
	maybe := func(feature byte, c []byte) {
		if rnd.IntN(2) == 0 {
			features |= feature
			chunks = append(chunks, c)
		}
	}
	maybe(0, chunk("C2PA", []byte(data())))
	maybe(icc, chunk("ICCP", []byte(data())))
	if isLossy {
		maybe(alpha, chunk("ALPH", append([]byte{byte(rnd.IntN(2))}, make([]byte, width*height)...)))
	}
	chunks = append(chunks, image)
	maybe(exif, chunk("EXIF", []byte(data())))
	maybe(xmp, chunk("XMP ", []byte(data())))
	if len(chunks) == 1 {
		return chunks
	}
	return slices.Insert(chunks, 0, vp8x(features, width, height))
}
