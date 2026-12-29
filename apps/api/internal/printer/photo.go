package printer

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	_ "image/jpeg" // registers the format for image.Decode
	_ "image/png"  // registers the format for image.Decode
	"net/http"
	"time"
)

// MaxPhotoBytes is the largest photo accepted.
const MaxPhotoBytes = 5 << 20

// maxPhotoPixels bounds the memory to decode a photo: a small file can hold a
// huge image.
const maxPhotoPixels = 25_000_000

const (
	// ReasonUnsupportedImage means the file is not a complete JPEG, PNG or WebP
	// image.
	ReasonUnsupportedImage = "unsupported_image"
	// ReasonTooManyPixels means the image has more than 25 megapixels.
	ReasonTooManyPixels = "too_many_pixels"
)

var (
	// ErrPhotoNotFound means the printer has no photo or does not exist.
	ErrPhotoNotFound = errors.New("photo not found")
	// ErrPhotoTooLarge means the photo has more than MaxPhotoBytes.
	ErrPhotoTooLarge = errors.New("photo too large")
)

// Photo is the picture of a printer, sent by the user.
type Photo struct {
	ContentType string
	Data        []byte
	// Version changes with every new photo; see Config.PhotoVersion.
	Version string
}

// SetPhoto saves or replaces the photo of a printer and returns its version. It
// returns a *ValidationError, ErrPhotoTooLarge or ErrNotFound when it cannot.
func (r *Registry) SetPhoto(ctx context.Context, id ID, data []byte) (version string, err error) {
	if len(data) > MaxPhotoBytes {
		return "", ErrPhotoTooLarge
	}
	contentType, reason := r.checkPhoto(data)
	if reason != "" {
		return "", &ValidationError{Fields: []FieldError{{"file", reason}}}
	}
	return r.store.SetPrinterPhoto(ctx, id, contentType, data, time.Now())
}

// Photo returns the photo of a printer, or ErrPhotoNotFound.
func (r *Registry) Photo(ctx context.Context, id ID) (Photo, error) {
	return r.store.PrinterPhoto(ctx, id)
}

// DeletePhoto removes the photo of a printer, if it has one, or returns
// ErrNotFound.
func (r *Registry) DeletePhoto(ctx context.Context, id ID) error {
	return r.store.DeletePrinterPhoto(ctx, id)
}

// checkPhoto tells the type of an image by its content, never by its name or by
// what the browser says, or the reason to refuse it.
func (r *Registry) checkPhoto(data []byte) (contentType, reason string) {
	contentType = http.DetectContentType(data)
	switch contentType {
	case "image/jpeg", "image/png":
		return contentType, r.tryDecode(data)
	case "image/webp":
		// The standard library does not read WebP. Its header has the size of the
		// rest of the file, which shows when a part is missing.
		if size := binary.LittleEndian.Uint32(data[4:]); int(size) <= len(data)-8 {
			return contentType, ""
		}
	}
	return "", ReasonUnsupportedImage
}

// tryDecode decodes the whole image, because a file that was cut still has a
// good header.
func (r *Registry) tryDecode(data []byte) (reason string) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return ReasonUnsupportedImage
	}
	if config.Width*config.Height > maxPhotoPixels {
		return ReasonTooManyPixels
	}
	r.decoding.Lock()
	defer r.decoding.Unlock()
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return ReasonUnsupportedImage
	}
	return ""
}
