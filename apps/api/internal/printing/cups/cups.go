// Package cups is a printing provider that talks IPP to a CUPS server.
//
// IPP is a binary protocol carried over HTTP POST. goipp encodes and decodes
// the messages; this package builds the few requests PrintHub needs and maps
// IPP attributes to PrintHub's types.
package cups

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/OpenPrinting/goipp"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
)

// requestTimeout bounds every IPP call except Submit.
const requestTimeout = 10 * time.Second

// A big document takes minutes on a slow network, so Submit ends when nothing
// moves for submitIdle instead of after a short total time. submitMax ends the
// ones that move but never finish.
const (
	submitIdle = 30 * time.Second
	submitMax  = 5 * time.Minute
)

// Provider talks to CUPS servers. Each call gets the server's address, e.g.
// "http://print-bridge:631": the one PrintHub uses can change at any time.
type Provider struct {
	http      *http.Client
	user      string
	simulated bool
	requestID atomic.Uint32
}

// New returns a Provider. simulated marks its printers as not real hardware
// (e.g. the development CUPS container with virtual queues).
func New(simulated bool) *Provider {
	return &Provider{
		// No overall client timeout: uploads may take long. Each call sets a
		// context deadline instead.
		http:      &http.Client{},
		user:      "printhub",
		simulated: simulated,
	}
}

// Simulated reports whether the printers are not real hardware.
func (p *Provider) Simulated() bool { return p.simulated }

// ippURI returns the same address with the ipp:// scheme (ipps:// for https).
func ippURI(server, path string) string {
	return "ipp" + strings.TrimPrefix(server, "http") + path
}

func queuePath(queue string) string { return "/printers/" + url.PathEscape(queue) }

func (p *Provider) newRequest(op goipp.Op) *goipp.Message {
	m := goipp.NewRequest(goipp.DefaultVersion, op, p.requestID.Add(1))
	m.Operation.Add(goipp.MakeAttr("attributes-charset", goipp.TagCharset, goipp.String("utf-8")))
	m.Operation.Add(goipp.MakeAttr("attributes-natural-language", goipp.TagLanguage, goipp.String("en-us")))
	return m
}

// statusError is a non-successful IPP status.
type statusError struct{ status goipp.Status }

func (e statusError) Error() string { return "cups: " + e.status.String() }

// do sends an IPP request to a path of the server and returns the decoded
// response.
func (p *Provider) do(ctx context.Context, server, path string, req *goipp.Message) (*goipp.Message, error) {
	return p.send(ctx, server, path, req, nil, func() {})
}

// send is do for a request with a document, if doc is not nil: it is streamed
// after the IPP message. send calls progress when a part of the document leaves
// and when a part of the response arrives.
func (p *Provider) send(ctx context.Context, server, path string, req *goipp.Message, doc io.Reader, progress func()) (*goipp.Message, error) {
	payload, err := req.EncodeBytes()
	if err != nil {
		return nil, fmt.Errorf("cups: encode request: %w", err)
	}
	var body io.Reader = bytes.NewReader(payload)
	if doc != nil {
		body = io.MultiReader(body, progressReader{doc, progress})
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, server+path, body)
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", goipp.ContentType)
	httpReq.Header.Set("Accept", goipp.ContentType)

	resp, err := p.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("cups: %w", err)
	}
	defer resp.Body.Close()
	progress()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cups: HTTP %s", resp.Status)
	}

	var msg goipp.Message
	if err := msg.Decode(progressReader{resp.Body, progress}); err != nil {
		return nil, fmt.Errorf("cups: decode response: %w", err)
	}
	// Success statuses are 0x0000-0x00ff (e.g. "ok, ignored attributes").
	if status := goipp.Status(msg.Code); status > 0x00ff {
		return nil, statusError{status}
	}
	return &msg, nil
}

func hasStatus(err error, status goipp.Status) bool {
	var se statusError
	return errors.As(err, &se) && se.status == status
}

// Queues lists the server's queues (CUPS-Get-Printers).
func (p *Provider) Queues(ctx context.Context, server string) ([]printer.Queue, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req := p.newRequest(goipp.OpCupsGetPrinters)
	req.Operation.Add(goipp.MakeAttr("requested-attributes", goipp.TagKeyword,
		goipp.String("printer-name"), goipp.String("printer-info"), goipp.String("printer-make-and-model")))

	resp, err := p.do(ctx, server, "/", req)
	if hasStatus(err, goipp.StatusErrorNotFound) {
		return nil, nil // how CUPS says that it has no queues
	}
	if err != nil {
		return nil, err
	}

	var queues []printer.Queue
	for _, g := range resp.Groups {
		if g.Tag != goipp.TagPrinterGroup {
			continue
		}
		a := attrs(g.Attrs)
		if name := a.string("printer-name"); name != "" {
			queues = append(queues, printer.Queue{
				Name:        name,
				Description: a.string("printer-info"),
				Model:       a.string("printer-make-and-model"),
			})
		}
	}
	return queues, nil
}

// printerStopped is the IPP printer-state of a paused queue (RFC 8011; idle
// is 3, processing is 4).
const printerStopped = 5

// Inspect reads the state, the model and the "-supported" attributes of a
// queue. It is online when it accepts jobs and is not stopped.
func (p *Provider) Inspect(ctx context.Context, d printer.Destination) (printer.QueueState, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req := p.newRequest(goipp.OpGetPrinterAttributes)
	req.Operation.Add(goipp.MakeAttr("printer-uri", goipp.TagURI, goipp.String(ippURI(d.Server, queuePath(d.Queue)))))
	req.Operation.Add(goipp.MakeAttr("requested-attributes", goipp.TagKeyword,
		goipp.String("printer-state"), goipp.String("printer-is-accepting-jobs"), goipp.String("printer-make-and-model"),
		goipp.String("print-color-mode-supported"), goipp.String("color-supported"), goipp.String("media-supported"),
		goipp.String("orientation-requested-supported"), goipp.String("sides-supported"),
		goipp.String("copies-supported"), goipp.String("page-ranges-supported")))

	resp, err := p.do(ctx, d.Server, queuePath(d.Queue), req)
	if hasStatus(err, goipp.StatusErrorNotFound) {
		return printer.QueueState{}, printing.ErrQueueNotFound
	}
	if err != nil {
		return printer.QueueState{}, err
	}

	a := attrs(resp.Printer)
	status := printer.StatusOffline
	if state, _ := a.int("printer-state"); a.bool("printer-is-accepting-jobs") && state != printerStopped {
		status = printer.StatusOnline
	}
	return printer.QueueState{
		Model:        a.string("printer-make-and-model"),
		Status:       status,
		Capabilities: capabilitiesFrom(a),
	}, nil
}

func capabilitiesFrom(a attrs) printer.Capabilities {
	var c printer.Capabilities

	modes := a.strings("print-color-mode-supported")
	if len(modes) == 0 && a.bool("color-supported") {
		modes = []string{"color", "monochrome"}
	}
	hasColor := false
	for _, m := range modes {
		if m == "color" {
			hasColor = true
		}
	}
	if hasColor {
		c.ColorModes = append(c.ColorModes, printer.ColorModeColor)
	}
	// Every printer can print in black and white.
	c.ColorModes = append(c.ColorModes, printer.ColorModeMonochrome)

	for _, media := range a.strings("media-supported") {
		if size, ok := paperSizeFromMedia[media]; ok {
			c.PaperSizes = append(c.PaperSizes, size)
		}
	}

	orientations := a.ints("orientation-requested-supported")
	if len(orientations) == 0 {
		orientations = []int{orientationPortrait, orientationLandscape}
	}
	for _, o := range orientations {
		switch o {
		case orientationPortrait:
			c.Orientations = append(c.Orientations, printer.OrientationPortrait)
		case orientationLandscape:
			c.Orientations = append(c.Orientations, printer.OrientationLandscape)
		}
	}

	for _, s := range a.strings("sides-supported") {
		if s == sidesTwoSidedLong {
			c.Duplex = true
		}
	}

	c.MaxCopies = 1
	if r, ok := a.rangeUpper("copies-supported"); ok {
		c.MaxCopies = r
	}
	c.PageRanges = a.bool("page-ranges-supported")
	return c
}

// IPP keyword and enum values used in job attributes.
const (
	orientationPortrait  = 3
	orientationLandscape = 4
	sidesOneSided        = "one-sided"
	sidesTwoSidedLong    = "two-sided-long-edge"
)

// mediaFromPaperSize maps PrintHub paper sizes to IPP "media" keywords (PWG 5101.1).
var mediaFromPaperSize = map[printer.PaperSize]string{
	"A4":     "iso_a4_210x297mm",
	"Letter": "na_letter_8.5x11in",
	"Legal":  "na_legal_8.5x14in",
}

var paperSizeFromMedia = func() map[string]printer.PaperSize {
	m := make(map[string]printer.PaperSize, len(mediaFromPaperSize))
	for size, media := range mediaFromPaperSize {
		m[media] = size
	}
	return m
}()

// progressReader calls progress every time it reads something.
type progressReader struct {
	io.Reader
	progress func()
}

func (r progressReader) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	if n > 0 {
		r.progress()
	}
	return n, err
}

// Submit sends the document to the queue with Print-Job and returns the CUPS
// job ID. The document is streamed after the IPP message, never buffered. It
// returns printing.ErrSubmitTimeout when the server stops taking the document
// or stops answering.
func (p *Provider) Submit(ctx context.Context, to printer.Destination, doc io.Reader, opts printer.Options) (string, error) {
	ctx, cancelMax := context.WithTimeoutCause(ctx, submitMax, printing.ErrSubmitTimeout)
	defer cancelMax()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(submitIdle, func() { cancel(printing.ErrSubmitTimeout) })
	defer idle.Stop()
	// The transport may read the document a last time after Submit returned.
	// That restarts the timer, which then cancels a context nobody uses.
	progress := func() { idle.Reset(submitIdle) }

	req := p.newRequest(goipp.OpPrintJob)
	req.Operation.Add(goipp.MakeAttr("printer-uri", goipp.TagURI, goipp.String(ippURI(to.Server, queuePath(to.Queue)))))
	req.Operation.Add(goipp.MakeAttr("requesting-user-name", goipp.TagName, goipp.String(p.user)))
	req.Operation.Add(goipp.MakeAttr("job-name", goipp.TagName, goipp.String("PrintHub")))
	req.Operation.Add(goipp.MakeAttr("document-format", goipp.TagMimeType, goipp.String("application/pdf")))
	for _, attr := range jobAttributes(opts) {
		req.Job.Add(attr)
	}

	resp, err := p.send(ctx, to.Server, queuePath(to.Queue), req, doc, progress)
	switch {
	case hasStatus(err, goipp.StatusErrorNotAcceptingJobs), hasStatus(err, goipp.StatusErrorNotFound):
		return "", printing.ErrPrinterUnavailable
	case err != nil && errors.Is(context.Cause(ctx), printing.ErrSubmitTimeout):
		return "", printing.ErrSubmitTimeout
	case err != nil:
		return "", err
	}

	id, ok := attrs(resp.Job).int("job-id")
	if !ok {
		return "", errors.New("cups: Print-Job response has no job-id")
	}
	return strconv.Itoa(id), nil
}

// jobAttributes encodes print options as IPP job template attributes.
func jobAttributes(opts printer.Options) []goipp.Attribute {
	attrs := []goipp.Attribute{
		goipp.MakeAttr("copies", goipp.TagInteger, goipp.Integer(opts.Copies)),
		goipp.MakeAttr("print-color-mode", goipp.TagKeyword, goipp.String(string(opts.ColorMode))),
	}
	if media, ok := mediaFromPaperSize[opts.PaperSize]; ok {
		attrs = append(attrs, goipp.MakeAttr("media", goipp.TagKeyword, goipp.String(media)))
	}
	orientation := orientationPortrait
	if opts.Orientation == printer.OrientationLandscape {
		orientation = orientationLandscape
	}
	attrs = append(attrs, goipp.MakeAttr("orientation-requested", goipp.TagEnum, goipp.Integer(orientation)))

	sides := sidesOneSided
	if opts.Duplex {
		sides = sidesTwoSidedLong
	}
	attrs = append(attrs, goipp.MakeAttr("sides", goipp.TagKeyword, goipp.String(sides)))

	if opts.PageRanges != "" {
		// Already validated against the printer; a parse error cannot happen here.
		if ranges, err := printer.ParsePageRanges(opts.PageRanges); err == nil && len(ranges) > 0 {
			values := make([]goipp.Value, len(ranges))
			for i, r := range ranges {
				values[i] = goipp.Range{Lower: r.First, Upper: r.Last}
			}
			attrs = append(attrs, goipp.MakeAttr("page-ranges", goipp.TagRange, values[0], values[1:]...))
		}
	}
	return attrs
}

// IPP job-state values (RFC 8011).
const (
	jobPending           = 3
	jobPendingHeld       = 4
	jobProcessing        = 5
	jobProcessingStopped = 6
	jobCanceled          = 7
	jobAborted           = 8
	jobCompleted         = 9
)

func (p *Provider) jobRequest(op goipp.Op, server, jobID string) (*goipp.Message, error) {
	id, err := strconv.Atoi(jobID)
	// Without a server, the job is from before its address was in the database.
	if err != nil || server == "" {
		return nil, printing.ErrUnknownJob
	}
	req := p.newRequest(op)
	req.Operation.Add(goipp.MakeAttr("job-uri", goipp.TagURI, goipp.String(ippURI(server, "/jobs/"+strconv.Itoa(id)))))
	req.Operation.Add(goipp.MakeAttr("requesting-user-name", goipp.TagName, goipp.String(p.user)))
	return req, nil
}

// JobStatus maps the CUPS job-state.
func (p *Provider) JobStatus(ctx context.Context, server, jobID string) (printing.JobStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := p.jobRequest(goipp.OpGetJobAttributes, server, jobID)
	if err != nil {
		return printing.JobStatus{}, err
	}
	req.Operation.Add(goipp.MakeAttr("requested-attributes", goipp.TagKeyword,
		goipp.String("job-state"), goipp.String("job-state-message")))

	resp, err := p.do(ctx, server, "/jobs", req)
	if hasStatus(err, goipp.StatusErrorNotFound) {
		return printing.JobStatus{}, printing.ErrUnknownJob
	}
	if err != nil {
		return printing.JobStatus{}, err
	}

	a := attrs(resp.Job)
	state, _ := a.int("job-state")
	st := printing.JobStatus{Message: a.string("job-state-message")}
	switch state {
	case jobPending, jobPendingHeld:
		st.State = printing.JobPending
	case jobProcessing, jobProcessingStopped:
		st.State = printing.JobProcessing
	case jobCanceled:
		st.State = printing.JobCancelled
	case jobAborted:
		st.State = printing.JobFailed
	case jobCompleted:
		st.State = printing.JobCompleted
	default:
		return printing.JobStatus{}, fmt.Errorf("cups: unexpected job-state %d", state)
	}
	return st, nil
}

// Cancel cancels a job that has not finished yet.
func (p *Provider) Cancel(ctx context.Context, server, jobID string) error {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()

	req, err := p.jobRequest(goipp.OpCancelJob, server, jobID)
	if err != nil {
		return err
	}
	_, err = p.do(ctx, server, "/jobs", req)
	switch {
	case hasStatus(err, goipp.StatusErrorNotFound):
		return printing.ErrUnknownJob
	case hasStatus(err, goipp.StatusErrorNotPossible):
		return printing.ErrJobFinished
	}
	return err
}
