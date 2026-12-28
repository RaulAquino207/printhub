package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"

	"github.com/RaulAquino207/printhub/apps/api/internal/document"
	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

// JobStore reads jobs. *store.Store satisfies it.
type JobStore interface {
	GetJob(ctx context.Context, id job.ID) (*job.Job, error)
	ListJobs(ctx context.Context, statuses []job.Status, limit int) ([]*job.Job, error)
}

// JobRunner is the background worker as seen by HTTP handlers.
// *worker.Worker satisfies it.
type JobRunner interface {
	// Cancel cancels a job; the error matches job.ErrInvalidTransition when
	// the job can no longer be cancelled.
	Cancel(ctx context.Context, id job.ID) (*job.Job, error)
}

// DocumentStore keeps uploaded files. *document.Storage satisfies it.
type DocumentStore interface {
	Save(id string, r io.Reader) (int64, error)
	Remove(id string) error
	MaxBytes() int64
}

const (
	// maxFieldBytes bounds the non-file form fields (printerId, options).
	maxFieldBytes = 64 << 10
	// multipartOverhead is allowed on top of the file for boundaries, part
	// headers and the other fields.
	multipartOverhead = 1 << 20
	maxFilenameRunes  = 200
	defaultFilename   = "documento.pdf"

	defaultListLimit = 50
	maxListLimit     = 200
)

var allStatuses = []job.Status{
	job.StatusQueued, job.StatusProcessing, job.StatusSubmitted, job.StatusPrinting,
	job.StatusCompleted, job.StatusFailed, job.StatusCancelled,
}

// optionsRequest is the JSON contract of the "options" form field.
type optionsRequest struct {
	Copies      int                 `json:"copies"`
	ColorMode   printer.ColorMode   `json:"colorMode"`
	PaperSize   printer.PaperSize   `json:"paperSize"`
	Orientation printer.Orientation `json:"orientation"`
	Duplex      bool                `json:"duplex"`
	PageRanges  string              `json:"pageRanges"`
}

// createJob accepts multipart/form-data with the fields "printerId",
// "options" (JSON) and "file" (the PDF), in any order.
//
// The body is read as a stream: the file goes straight to disk, never fully
// into memory. If anything fails after the file is stored, it is removed.
func (s *server) createJob(w http.ResponseWriter, r *http.Request) {
	// Hard cap on the whole body, whatever the client declares.
	r.Body = http.MaxBytesReader(w, r.Body, s.documents.MaxBytes()+multipartOverhead)

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected a multipart/form-data body")
		return
	}

	id := job.ID(rand.Text())
	jobSaved := false
	// Whatever happens next, a stored file without a saved job is removed.
	// Removing a file that was never stored does nothing.
	defer func() {
		if jobSaved {
			return
		}
		if err := s.documents.Remove(string(id)); err != nil {
			s.logger.Error("remove orphan document", "job_id", id, "error", err)
		}
	}()

	req, err := s.readUpload(mr, id)
	if err != nil {
		s.uploadError(w, err)
		return
	}
	if user, ok := userFrom(r.Context()); ok {
		req.CreatedBy = user.Username
	}

	j, err := s.jobs.Create(r.Context(), req)
	var invalid *job.RequestError
	if errors.As(err, &invalid) {
		writeValidationError(w, toFieldErrors(invalid.Fields))
		return
	}
	if err != nil {
		s.logger.Error("create job", "job_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not create the job")
		return
	}
	jobSaved = true

	s.logger.Info("job created", "job_id", id, "printer_id", j.Printer.ID, "size_bytes", j.Document.SizeBytes)
	w.Header().Set("Location", "/api/v1/jobs/"+string(id))
	writeJSON(w, http.StatusCreated, toJobResponse(j))
}

// readUpload turns the multipart body into a request for the job with the
// given ID. Content problems go into the request, to be answered together;
// size and I/O problems are returned as errors.
func (s *server) readUpload(mr *multipart.Reader, id job.ID) (job.Request, error) {
	req := job.Request{ID: id, DocumentProblem: job.ReasonRequired, OptionsProblem: job.ReasonRequired}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return req, nil
		}
		if err != nil {
			return req, err
		}
		err = s.readPart(part, &req)
		part.Close()
		if err != nil {
			return req, err
		}
	}
}

func (s *server) readPart(part *multipart.Part, req *job.Request) error {
	switch part.FormName() {
	case "printerId":
		b, err := readField(part)
		if err != nil {
			return err
		}
		req.PrinterID = printer.ID(strings.TrimSpace(string(b)))

	case "options":
		b, err := readField(part)
		if err != nil {
			return err
		}
		req.OptionsProblem = ""
		if req.Options, err = decodeOptions(b); err != nil {
			req.OptionsProblem = printer.ReasonInvalidFormat
		}

	case "file":
		if req.DocumentProblem != job.ReasonRequired {
			return errors.New("more than one file")
		}
		size, err := s.documents.Save(string(req.ID), part)
		if errors.Is(err, document.ErrNotPDF) {
			req.DocumentProblem = job.ReasonNotPDF
			return nil
		}
		if err != nil {
			return err
		}
		req.DocumentProblem = ""
		req.Document = job.Document{Name: cleanFilename(part.FileName()), SizeBytes: size}
	}
	return nil
}

func toFieldErrors(fields []printer.FieldError) []fieldError {
	out := make([]fieldError, len(fields))
	for i, f := range fields {
		out[i] = fieldError(f)
	}
	return out
}

// uploadError answers for failures while reading the body.
func (s *server) uploadError(w http.ResponseWriter, err error) {
	var maxBytesErr *http.MaxBytesError
	switch {
	case errors.As(err, &maxBytesErr), errors.Is(err, document.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "file_too_large",
			fmt.Sprintf("the file exceeds %d bytes", s.documents.MaxBytes()))
	case errors.Is(err, errFieldTooLarge):
		writeError(w, http.StatusBadRequest, "invalid_request", "a form field is too large")
	default:
		// Malformed multipart bodies end up here; the details stay in the log.
		s.logger.Warn("read upload", "error", err)
		writeError(w, http.StatusBadRequest, "invalid_request", "could not read the upload")
	}
}

var errFieldTooLarge = errors.New("form field too large")

// readField reads a small form field, refusing anything above maxFieldBytes.
func readField(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxFieldBytes+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxFieldBytes {
		return nil, errFieldTooLarge
	}
	return b, nil
}

func decodeOptions(data []byte) (printer.Options, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var req optionsRequest
	if err := dec.Decode(&req); err != nil {
		return printer.Options{}, err
	}
	return printer.Options(req), nil
}

// cleanFilename keeps a display name for the document. It is only metadata:
// files are stored under the job ID, never under this name.
func cleanFilename(name string) string {
	// Some clients send a full path, with either separator.
	name = path.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if runes := []rune(name); len(runes) > maxFilenameRunes {
		name = string(runes[:maxFilenameRunes])
	}
	if name == "" || name == "." || name == "/" {
		return defaultFilename
	}
	return name
}

type jobListResponse struct {
	Jobs []jobResponse `json:"jobs"`
}

// listJobs answers GET /api/v1/jobs?status=queued,printing&limit=50, newest
// first. Without status, every status is included.
func (s *server) listJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var fields []fieldError

	var statuses []job.Status
	if raw := q.Get("status"); raw != "" {
		for part := range strings.SplitSeq(raw, ",") {
			st := job.Status(strings.TrimSpace(part))
			if !slices.Contains(allStatuses, st) {
				fields = append(fields, fieldError{Field: "status", Reason: "invalid"})
				break
			}
			statuses = append(statuses, st)
		}
	}

	limit := defaultListLimit
	if raw := q.Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > maxListLimit {
			fields = append(fields, fieldError{Field: "limit", Reason: "out_of_range"})
		}
		limit = n
	}

	if len(fields) > 0 {
		writeValidationError(w, fields)
		return
	}

	jobs, err := s.store.ListJobs(r.Context(), statuses, limit)
	if err != nil {
		s.logger.Error("list jobs", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not list jobs")
		return
	}

	resp := jobListResponse{Jobs: make([]jobResponse, 0, len(jobs))}
	for _, j := range jobs {
		resp.Jobs = append(resp.Jobs, toJobResponse(j))
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *server) getJob(w http.ResponseWriter, r *http.Request) {
	id := job.ID(chi.URLParam(r, "id"))

	j, err := s.store.GetJob(r.Context(), id)
	if errors.Is(err, job.ErrNotFound) {
		writeError(w, http.StatusNotFound, "job_not_found", "job not found")
		return
	}
	if err != nil {
		s.logger.Error("get job", "job_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not get the job")
		return
	}
	writeJSON(w, http.StatusOK, toJobResponse(j))
}

func (s *server) cancelJob(w http.ResponseWriter, r *http.Request) {
	id := job.ID(chi.URLParam(r, "id"))

	j, err := s.worker.Cancel(r.Context(), id)
	switch {
	case errors.Is(err, job.ErrNotFound):
		writeError(w, http.StatusNotFound, "job_not_found", "job not found")
	case errors.Is(err, job.ErrInvalidTransition):
		writeError(w, http.StatusConflict, "job_not_cancellable", "the job can no longer be cancelled")
	case err != nil:
		s.logger.Error("cancel job", "job_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not cancel the job")
	default:
		writeJSON(w, http.StatusOK, toJobResponse(j))
	}
}

type jobResponse struct {
	ID            string               `json:"id"`
	Status        job.Status           `json:"status"`
	Printer       jobPrinterResponse   `json:"printer"`
	Document      documentResponse     `json:"document"`
	Options       optionsRequest       `json:"options"`
	ProviderJobID string               `json:"providerJobId,omitempty"`
	FailureReason string               `json:"failureReason,omitempty"`
	CreatedBy     string               `json:"createdBy"`
	CreatedAt     time.Time            `json:"createdAt"`
	UpdatedAt     time.Time            `json:"updatedAt"`
	History       []transitionResponse `json:"history"`
}

type jobPrinterResponse struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Model     string `json:"model"`
	Simulated bool   `json:"simulated"`
}

type documentResponse struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
}

type transitionResponse struct {
	Status job.Status `json:"status"`
	At     time.Time  `json:"at"`
}

// toJobResponse maps a job to its JSON contract. Times are always UTC, so
// clients see the same representation whether the job came from memory or
// from the database.
func toJobResponse(j *job.Job) jobResponse {
	history := make([]transitionResponse, len(j.History))
	for i, tr := range j.History {
		history[i] = transitionResponse{Status: tr.Status, At: tr.At.UTC()}
	}
	return jobResponse{
		ID:     string(j.ID),
		Status: j.Status,
		Printer: jobPrinterResponse{
			ID:        string(j.Printer.ID),
			Name:      j.Printer.Name,
			Model:     j.Printer.Model,
			Simulated: j.Printer.Simulated,
		},
		Document:      documentResponse{Name: j.Document.Name, SizeBytes: j.Document.SizeBytes},
		Options:       optionsRequest(j.Options),
		ProviderJobID: j.ProviderJobID,
		FailureReason: j.FailureReason,
		CreatedBy:     j.CreatedBy,
		CreatedAt:     j.CreatedAt().UTC(),
		UpdatedAt:     j.UpdatedAt().UTC(),
		History:       history,
	}
}
