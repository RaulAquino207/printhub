package job

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

// Reasons reported for an invalid Request, next to the printer.Reason* ones.
// They are stable codes, not messages.
const (
	ReasonNotPDF      = "not_pdf"
	ReasonNotFound    = "not_found"
	ReasonUnavailable = "unavailable"
)

// Request is what a user asks to print. Whoever reads it reports a document or
// options that could not be read as a problem (a Reason*), so that every
// invalid field is answered at once.
type Request struct {
	ID              ID
	PrinterID       printer.ID
	Document        Document
	DocumentProblem string
	Options         printer.Options
	OptionsProblem  string
	CreatedBy       string
}

// RequestError lists every invalid field of a Request.
type RequestError struct {
	Fields []printer.FieldError
}

func (e *RequestError) Error() string {
	return fmt.Sprintf("invalid print request: %v", e.Fields)
}

// ValidateRequest decides whether a request can become a job on p, the printer
// it names, or nil when there is no such printer. Options are only checked
// against a printer that is online: the others may not report what they support.
func ValidateRequest(req Request, p *printer.Printer) []printer.FieldError {
	var fields []printer.FieldError
	add := func(field, reason string) {
		fields = append(fields, printer.FieldError{Field: field, Reason: reason})
	}
	online := p != nil && p.Status == printer.StatusOnline

	if req.DocumentProblem != "" {
		add("file", req.DocumentProblem)
	}

	switch {
	case req.PrinterID == "":
		add("printerId", printer.ReasonRequired)
	case p == nil:
		add("printerId", ReasonNotFound)
	case !online:
		add("printerId", ReasonUnavailable)
	}

	if req.OptionsProblem != "" {
		add("options", req.OptionsProblem)
	} else if online {
		var invalid *printer.OptionsError
		if errors.As(req.Options.Validate(p.Capabilities), &invalid) {
			fields = append(fields, invalid.Fields...)
		}
	}
	return fields
}

// ErrPrinterChanged means the printer stopped printing to the destination the
// request was checked against: it was deleted, linked to another queue or its
// server changed.
var ErrPrinterChanged = errors.New("printer changed while creating the job")

// Store saves new jobs. *store.Store satisfies it.
type Store interface {
	// CreateJob returns ErrPrinterChanged unless j's printer still prints to
	// the given destination.
	CreateJob(ctx context.Context, j *Job, to printer.Destination) error
}

// Printers looks up a printer and its current state. *printer.Registry
// satisfies it.
type Printers interface {
	Get(ctx context.Context, id printer.ID) (printer.Printer, error)
}

// Service creates print jobs.
type Service struct {
	store    Store
	printers Printers
	onQueued func()
}

// NewService returns a Service. It calls onQueued after each job is saved, to
// wake whoever prints it.
func NewService(store Store, printers Printers, onQueued func()) *Service {
	return &Service{store: store, printers: printers, onQueued: onQueued}
}

// Create queues a job, or returns a *RequestError when the request is invalid.
func (s *Service) Create(ctx context.Context, req Request) (*Job, error) {
	var target *printer.Printer
	p, err := s.printers.Get(ctx, req.PrinterID)
	if err == nil {
		target = &p
	} else if !errors.Is(err, printer.ErrNotFound) {
		return nil, fmt.Errorf("get printer %s: %w", req.PrinterID, err)
	}

	if fields := ValidateRequest(req, target); len(fields) > 0 {
		return nil, &RequestError{Fields: fields}
	}

	j := New(req.ID, SnapshotOf(p), req.Document, req.Options, time.Now())
	j.CreatedBy = req.CreatedBy
	err = s.store.CreateJob(ctx, j, p.Destination)
	if errors.Is(err, ErrPrinterChanged) {
		return nil, &RequestError{Fields: []printer.FieldError{{Field: "printerId", Reason: ReasonUnavailable}}}
	}
	if err != nil {
		return nil, err
	}
	s.onQueued()
	return j, nil
}
