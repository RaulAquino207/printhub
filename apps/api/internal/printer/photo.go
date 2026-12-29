package printer

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"image/png"
	"net/http"
	"time"
)

// MaxPhotoBytes is the largest photo accepted.
const MaxPhotoBytes = 5 << 20

// ReasonUnsupportedImage means the file is not a JPEG, PNG or WebP image.
const ReasonUnsupportedImage = "unsupported_image"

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
	contentType, ok := imageType(data)
	if !ok {
		return "", &ValidationError{Fields: []FieldError{{"file", ReasonUnsupportedImage}}}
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

// imageType tells the type of an image by its content, never by its name or by
// what the browser says. The standard library does not read WebP, so only its
// signature is checked.
func imageType(data []byte) (contentType string, ok bool) {
	contentType = http.DetectContentType(data)
	var err error
	switch contentType {
	case "image/jpeg":
		_, err = jpeg.DecodeConfig(bytes.NewReader(data))
	case "image/png":
		_, err = png.DecodeConfig(bytes.NewReader(data))
	case "image/webp":
	default:
		return "", false
	}
	return contentType, err == nil
}
