// Package mock is a simulated printing provider for development and tests.
// Nothing it reports comes from real hardware.
package mock

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
)

// Printer is a simulated queue.
type Printer struct {
	Queue        printer.Queue
	Status       printer.Status
	Capabilities printer.Capabilities
	// FailJobs makes every job on this printer fail once printing starts,
	// to exercise failure handling.
	FailJobs bool
}

// Timing controls how long simulated jobs take.
type Timing struct {
	// Queue is the time a job stays pending after it is submitted.
	Queue time.Duration
	// Print is the time a job spends processing before it finishes.
	Print time.Duration
}

// simJob is a submitted job. Its state is derived from the clock, so the mock
// needs no goroutines of its own.
type simJob struct {
	failJobs    bool
	submittedAt time.Time
	cancelled   bool
}

// Provider simulates a print server with the same queues at every address. It is
// safe for concurrent use: the worker and HTTP handlers call it at the same time.
type Provider struct {
	printers []Printer
	timing   Timing
	now      func() time.Time

	mu     sync.Mutex // guards jobs and nextID
	jobs   map[string]*simJob
	nextID int
}

// New returns a Provider that simulates the given printers. Jobs complete
// immediately unless Timing is set with SetTiming.
func New(printers ...Printer) *Provider {
	return &Provider{
		printers: printers,
		now:      time.Now,
		jobs:     make(map[string]*simJob),
	}
}

// SetTiming sets how long simulated jobs take.
func (p *Provider) SetTiming(t Timing) { p.timing = t }

// SetClock replaces the clock, so tests can move time forward.
func (p *Provider) SetClock(now func() time.Time) { p.now = now }

// Simulated reports that the printers are never real hardware.
func (p *Provider) Simulated() bool { return true }

// Queues lists the simulated queues.
func (p *Provider) Queues(context.Context, string) ([]printer.Queue, error) {
	queues := make([]printer.Queue, len(p.printers))
	for i, sp := range p.printers {
		queues[i] = sp.Queue
	}
	return queues, nil
}

// Inspect returns the simulated state of the queue.
func (p *Provider) Inspect(_ context.Context, d printer.Destination) (printer.QueueState, error) {
	sp, ok := p.find(d.Queue)
	if !ok {
		return printer.QueueState{}, printing.ErrQueueNotFound
	}
	return printer.QueueState{Model: sp.Queue.Model, Status: sp.Status, Capabilities: sp.Capabilities}, nil
}

func (p *Provider) find(queue string) (Printer, bool) {
	for _, sp := range p.printers {
		if printer.QueueKey(sp.Queue.Name) == printer.QueueKey(queue) {
			return sp, true
		}
	}
	return Printer{}, false
}

// Submit reads the whole document, as a real provider would, and queues a
// simulated job.
func (p *Provider) Submit(ctx context.Context, to printer.Destination, doc io.Reader, _ printer.Options) (string, error) {
	sp, ok := p.find(to.Queue)
	if !ok || sp.Status != printer.StatusOnline {
		return "", printing.ErrPrinterUnavailable
	}
	if _, err := io.Copy(io.Discard, doc); err != nil {
		return "", fmt.Errorf("mock: read document: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.nextID++
	id := fmt.Sprintf("mock-%d", p.nextID)
	p.jobs[id] = &simJob{failJobs: sp.FailJobs, submittedAt: p.now()}
	return id, nil
}

// JobStatus derives the job's state from the time elapsed since submission.
func (p *Provider) JobStatus(_ context.Context, _, id string) (printing.JobStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	j, ok := p.jobs[id]
	if !ok {
		return printing.JobStatus{}, printing.ErrUnknownJob
	}
	return p.stateOf(j), nil
}

// Cancel stops a pending or processing job.
func (p *Provider) Cancel(_ context.Context, _, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	j, ok := p.jobs[id]
	if !ok {
		return printing.ErrUnknownJob
	}
	switch p.stateOf(j).State {
	case printing.JobPending, printing.JobProcessing:
		j.cancelled = true
		return nil
	default:
		return printing.ErrJobFinished
	}
}

// stateOf must be called with p.mu held.
func (p *Provider) stateOf(j *simJob) printing.JobStatus {
	if j.cancelled {
		return printing.JobStatus{State: printing.JobCancelled}
	}
	elapsed := p.now().Sub(j.submittedAt)
	switch {
	case elapsed < p.timing.Queue:
		return printing.JobStatus{State: printing.JobPending}
	case j.failJobs:
		return printing.JobStatus{State: printing.JobFailed, Message: "simulated paper jam"}
	case elapsed < p.timing.Queue+p.timing.Print:
		return printing.JobStatus{State: printing.JobProcessing}
	default:
		return printing.JobStatus{State: printing.JobCompleted}
	}
}
