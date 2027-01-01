package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

type photoResponse struct {
	PhotoVersion string `json:"photoVersion"`
}

// setPhoto accepts multipart/form-data with the image in the field "file".
func (s *server) setPhoto(w http.ResponseWriter, r *http.Request) {
	data, err := readPhoto(w, r)
	if err != nil {
		s.writePhotoUploadError(w, err)
		return
	}
	id := printerID(r)
	version, err := s.printers.SetPhoto(r.Context(), id, data)
	if errors.Is(err, printer.ErrPhotoTooLarge) {
		s.writePhotoUploadError(w, err)
		return
	}
	if err != nil {
		s.writePrinterError(w, "save the photo", err)
		return
	}
	s.logger.Info("printer photo saved", "printer_id", id, "size_bytes", len(data))
	writeJSON(w, http.StatusOK, photoResponse{PhotoVersion: version})
}

// readPhoto returns the uploaded file. Photos are small, so it fits in memory.
func readPhoto(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, printer.MaxPhotoBytes+multipartOverhead)
	file, _, err := r.FormFile("file")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(file)
}

func (s *server) writePhotoUploadError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge), errors.Is(err, printer.ErrPhotoTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large",
			fmt.Sprintf("the photo exceeds %d bytes", printer.MaxPhotoBytes))
	case errors.Is(err, http.ErrMissingFile):
		writeValidationError(w, []fieldError{{Field: "file", Reason: printer.ReasonRequired}})
	default:
		s.logger.Warn("read photo upload", "error", err)
		writeError(w, http.StatusBadRequest, "invalid_request", "expected a multipart/form-data body with a file")
	}
}

// getPhoto answers with the image. The browser keeps a copy but asks again
// before each use, so the photo does not open after signing out.
func (s *server) getPhoto(w http.ResponseWriter, r *http.Request) {
	photo, err := s.printers.Photo(r.Context(), printerID(r))
	if err != nil {
		s.writePrinterError(w, "get the photo", err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", photo.ContentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", `"`+photo.Version+`"`)
	// Answers 304 when the browser already has this version.
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(photo.Data))
}

func (s *server) deletePhoto(w http.ResponseWriter, r *http.Request) {
	id := printerID(r)
	if err := s.printers.DeletePhoto(r.Context(), id); err != nil {
		s.writePrinterError(w, "delete the photo", err)
		return
	}
	s.logger.Info("printer photo deleted", "printer_id", id)
	w.WriteHeader(http.StatusNoContent)
}
