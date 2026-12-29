package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

// printerResponse is the API contract for a printer. It is separate from
// printer.Printer so the domain can change without silently changing the JSON.
type printerResponse struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Model     string  `json:"model"`
	QueueName *string `json:"queueName"`
	Status    string  `json:"status"`
	Simulated bool    `json:"simulated"`
	// PhotoVersion is "" when there is no photo.
	PhotoVersion string               `json:"photoVersion"`
	Capabilities capabilitiesResponse `json:"capabilities"`
}

type capabilitiesResponse struct {
	ColorModes   []printer.ColorMode   `json:"colorModes"`
	PaperSizes   []printer.PaperSize   `json:"paperSizes"`
	Orientations []printer.Orientation `json:"orientations"`
	Duplex       bool                  `json:"duplex"`
	PageRanges   bool                  `json:"pageRanges"`
	MaxCopies    int                   `json:"maxCopies"`
}

type printerListResponse struct {
	Printers []printerResponse `json:"printers"`
}

func toPrinterResponse(p printer.Printer) printerResponse {
	c := p.Capabilities
	return printerResponse{
		ID:           string(p.ID),
		Name:         p.Name,
		Model:        p.Model,
		QueueName:    nullable(p.Destination.Queue),
		Status:       string(p.Status),
		Simulated:    p.Simulated,
		PhotoVersion: p.PhotoVersion,
		Capabilities: capabilitiesResponse{
			ColorModes:   nonNil(c.ColorModes),
			PaperSizes:   nonNil(c.PaperSizes),
			Orientations: nonNil(c.Orientations),
			Duplex:       c.Duplex,
			PageRanges:   c.PageRanges,
			MaxCopies:    c.MaxCopies,
		},
	}
}

// nonNil turns a nil slice into an empty one, so it encodes as [] instead of null.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// nullable turns "" into nil, so it encodes as null.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// printerRequest is the body that creates or replaces a printer. A null
// queueName leaves it without a link.
type printerRequest struct {
	Name      string  `json:"name"`
	QueueName *string `json:"queueName"`
}

func decodePrinter(w http.ResponseWriter, r *http.Request) (name, queue string, ok bool) {
	var req printerRequest
	if err := decodeBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected a JSON body with name and queueName")
		return "", "", false
	}
	if req.QueueName != nil {
		queue = *req.QueueName
	}
	return req.Name, queue, true
}

// writePrinterError answers for the errors of printer.Registry. action says
// what failed, for the log.
func (s *server) writePrinterError(w http.ResponseWriter, action string, err error) {
	var invalid *printer.ValidationError
	switch {
	case errors.As(err, &invalid):
		writeValidationError(w, toFieldErrors(invalid.Fields))
	case errors.Is(err, printer.ErrNotFound):
		writeError(w, http.StatusNotFound, "printer_not_found", "printer not found")
	case errors.Is(err, printer.ErrPhotoNotFound):
		writeError(w, http.StatusNotFound, "photo_not_found", "the printer has no photo")
	case errors.Is(err, printer.ErrQueueTaken):
		writeError(w, http.StatusConflict, "queue_already_linked", "another printer is linked to this queue")
	case errors.Is(err, printer.ErrActiveJobs):
		writeError(w, http.StatusConflict, "active_jobs_exist", "wait for the unfinished jobs or cancel them first")
	default:
		s.logger.Error(action, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not "+action)
	}
}

func (s *server) listPrinters(w http.ResponseWriter, r *http.Request) {
	printers, err := s.printers.List(r.Context())
	if err != nil {
		s.writePrinterError(w, "list printers", err)
		return
	}

	resp := printerListResponse{Printers: make([]printerResponse, 0, len(printers))}
	for _, p := range printers {
		resp.Printers = append(resp.Printers, toPrinterResponse(p))
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) getPrinter(w http.ResponseWriter, r *http.Request) {
	p, err := s.printers.Get(r.Context(), printerID(r))
	if err != nil {
		s.writePrinterError(w, "get printer", err)
		return
	}
	writeJSON(w, http.StatusOK, toPrinterResponse(p))
}

func (s *server) createPrinter(w http.ResponseWriter, r *http.Request) {
	name, queue, ok := decodePrinter(w, r)
	if !ok {
		return
	}
	p, err := s.printers.Create(r.Context(), name, queue)
	if err != nil {
		s.writePrinterError(w, "create printer", err)
		return
	}
	s.logger.Info("printer created", "printer_id", p.ID)
	w.Header().Set("Location", "/api/v1/printers/"+string(p.ID))
	writeJSON(w, http.StatusCreated, toPrinterResponse(p))
}

func (s *server) updatePrinter(w http.ResponseWriter, r *http.Request) {
	name, queue, ok := decodePrinter(w, r)
	if !ok {
		return
	}
	p, err := s.printers.Update(r.Context(), printerID(r), name, queue)
	if err != nil {
		s.writePrinterError(w, "update printer", err)
		return
	}
	s.logger.Info("printer updated", "printer_id", p.ID)
	writeJSON(w, http.StatusOK, toPrinterResponse(p))
}

func (s *server) deletePrinter(w http.ResponseWriter, r *http.Request) {
	id := printerID(r)
	if err := s.printers.Delete(r.Context(), id); err != nil {
		s.writePrinterError(w, "delete printer", err)
		return
	}
	s.logger.Info("printer deleted", "printer_id", id)
	w.WriteHeader(http.StatusNoContent)
}

func printerID(r *http.Request) printer.ID { return printer.ID(chi.URLParam(r, "id")) }
