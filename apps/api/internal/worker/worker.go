// Package worker moves print jobs through their lifecycle in the background:
// it submits queued jobs to the printing provider, follows them until they
// finish, recovers jobs interrupted by a restart and removes documents that
// are no longer needed.
package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
)

// Store persists jobs. *store.Store satisfies it.
type Store interface {
	SaveJob(ctx context.Context, j *job.Job) error
	GetJob(ctx context.Context, id job.ID) (*job.Job, error)
	ListUnfinished(ctx context.Context) ([]*job.Job, error)
	PrintServerURL(ctx context.Context) (string, error)
}

// Printers looks up the current configuration of a printer.
type Printers interface {
	Get(ctx context.Context, id printer.ID) (printer.Printer, error)
}

// Provider runs jobs on printers. *mock.Provider satisfies it. A provider job
// ID only means something to the server that gave it.
type Provider interface {
	Submit(ctx context.Context, to printer.Destination, doc io.Reader, opts printer.Options) (string, error)
	JobStatus(ctx context.Context, server, providerJobID string) (printing.JobStatus, error)
	Cancel(ctx context.Context, server, providerJobID string) error
}

// Documents gives access to uploaded files. *document.Storage satisfies it.
type Documents interface {
	Open(id string) (io.ReadCloser, error)
	Remove(id string) error
	IDs() ([]string, error)
}

// Failure reasons stored in job.FailureReason. They are stable codes; the web
// maps them to pt-BR messages.
const (
	ReasonPrinterUnavailable = "printer_unavailable" // cannot take jobs or no longer registered
	ReasonDocumentMissing    = "document_missing"    // the uploaded file is gone
	ReasonSubmitFailed       = "submit_failed"       // the provider refused the job
	ReasonSubmitTimeout      = "submit_timeout"      // the provider stopped answering; it may still print
	ReasonInterrupted        = "interrupted"         // PrintHub stopped while submitting
	ReasonProviderLostJob    = "provider_lost_job"   // the provider no longer knows the job
	ReasonPrinterError       = "printer_error"       // the provider reported a failure
)

// saveTimeout bounds the save that still happens after a shutdown request.
const saveTimeout = 2 * time.Second

// Config holds the worker's dependencies and settings.
type Config struct {
	Store     Store
	Printers  Printers
	Provider  Provider
	Documents Documents
	Logger    *slog.Logger
	// Interval is how often the worker checks jobs when nothing wakes it.
	Interval time.Duration
	// Now returns the current time; defaults to time.Now.
	Now func() time.Time
}

// Worker processes jobs one at a time in a single goroutine. The database is
// the source of truth: each pass reads the unfinished jobs from the store, so
// nothing is lost if a wake-up signal is missed or the process restarts.
type Worker struct {
	cfg  Config
	wake chan struct{}
	// mu serializes changes to jobs between the worker's goroutine and
	// Cancel, which runs in HTTP handlers. It is never held while the provider
	// is called, because a print server may take long to answer.
	mu sync.Mutex
	// cancelling has the jobs whose cancellation waits for the provider. Until
	// the channel closes only Cancel changes the job, so it stays unfinished and
	// its printer and server cannot change. Guarded by mu.
	cancelling map[job.ID]chan struct{}
}

// New returns a Worker; call Run to start it.
func New(cfg Config) *Worker {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Worker{
		cfg: cfg,
		// Capacity 1: one pending signal is enough to trigger a new pass.
		wake:       make(chan struct{}, 1),
		cancelling: make(map[job.ID]chan struct{}),
	}
}

// Notify asks the worker to look at the jobs now instead of waiting for the
// next interval. It never blocks.
func (w *Worker) Notify() {
	select {
	case w.wake <- struct{}{}:
	default: // a pass is already pending
	}
}

// Run processes jobs until ctx is cancelled. Jobs left unfinished by a
// previous run are recovered on the first pass.
func (w *Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(w.cfg.Interval)
	defer ticker.Stop()

	for {
		w.pass(ctx)

		select {
		case <-ctx.Done():
			return
		case <-w.wake:
		case <-ticker.C:
		}
	}
}

// pass advances every unfinished job by at most one step, oldest first.
func (w *Worker) pass(ctx context.Context) {
	jobs, err := w.cfg.Store.ListUnfinished(ctx)
	if err != nil {
		if ctx.Err() == nil {
			w.cfg.Logger.Error("list unfinished jobs", "error", err)
		}
		return
	}
	for _, j := range jobs {
		if ctx.Err() != nil {
			return
		}
		w.advance(ctx, j)
	}
}

func (w *Worker) advance(ctx context.Context, j *job.Job) {
	switch j.Status {
	case job.StatusQueued:
		w.submit(ctx, j.ID)
	case job.StatusProcessing:
		// submit always moves the job out of processing before the next step,
		// so this one was left by a run that stopped mid-submission. The
		// provider may or may not have received it; failing is safer than
		// risking a duplicate print.
		w.fail(ctx, j, ReasonInterrupted)
	case job.StatusSubmitted, job.StatusPrinting:
		w.poll(ctx, j.ID)
	}
}

// startProcessing records that a queued job is about to be sent, so a crash
// during the submission is detectable on the next start. From here until the
// job leaves processing, only the worker's goroutine changes it.
func (w *Worker) startProcessing(ctx context.Context, id job.ID) (*job.Job, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	j, err := w.cfg.Store.GetJob(ctx, id)
	if err != nil {
		w.cfg.Logger.Error("load job", "job_id", id, "error", err)
		return nil, false
	}
	if err := j.StartProcessing(w.cfg.Now()); err != nil {
		return nil, false // cancelled since the pass started
	}
	return j, w.save(ctx, j)
}

func (w *Worker) submit(ctx context.Context, id job.ID) {
	j, ok := w.startProcessing(ctx, id)
	if !ok {
		return
	}

	p, err := w.cfg.Printers.Get(ctx, j.Printer.ID)
	if ctx.Err() != nil {
		return // shutting down: see below
	}
	if err != nil || p.Status != printer.StatusOnline {
		w.fail(ctx, j, ReasonPrinterUnavailable)
		return
	}

	doc, err := w.cfg.Documents.Open(string(j.ID))
	if err != nil {
		w.cfg.Logger.Error("open document", "job_id", j.ID, "error", err)
		w.fail(ctx, j, ReasonDocumentMissing)
		return
	}
	defer doc.Close()

	providerJobID, err := w.cfg.Provider.Submit(ctx, p.Destination, doc, j.Options)
	switch {
	case err == nil:
		w.recordSubmitted(ctx, j, providerJobID)
	case ctx.Err() != nil:
		// Shutting down: leave the job in processing; the next start fails it
		// as interrupted.
	case errors.Is(err, printing.ErrPrinterUnavailable):
		w.fail(ctx, j, ReasonPrinterUnavailable)
	case errors.Is(err, printing.ErrSubmitTimeout):
		w.cfg.Logger.Warn("submit job", "job_id", j.ID, "error", err)
		w.fail(ctx, j, ReasonSubmitTimeout)
	default:
		w.cfg.Logger.Error("submit job", "job_id", j.ID, "error", err)
		w.fail(ctx, j, ReasonSubmitFailed)
	}
}

// recordSubmitted saves the ID that the provider gave to the job. It does so
// even while shutting down: without the ID, the job would be reported as
// interrupted while it prints.
func (w *Worker) recordSubmitted(ctx context.Context, j *job.Job, providerJobID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	if err := j.MarkSubmitted(providerJobID, w.cfg.Now()); err != nil {
		w.cfg.Logger.Error("mark submitted", "job_id", j.ID, "error", err)
		return
	}
	if w.save(ctx, j) {
		w.cfg.Logger.Info("job submitted", "job_id", j.ID, "provider_job_id", providerJobID)
	}
}

func (w *Worker) poll(ctx context.Context, id job.ID) {
	j, server, ok := w.startPoll(ctx, id)
	if !ok {
		return
	}
	st, err := w.cfg.Provider.JobStatus(ctx, server, j.ProviderJobID)
	lost := errors.Is(err, printing.ErrUnknownJob)
	if err != nil && !lost {
		// Possibly transient (provider unreachable): try again next pass.
		w.cfg.Logger.Warn("job status", "job_id", id, "error", err)
		return
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if j, ok = w.loadFollowed(ctx, id); !ok {
		return // cancelled, or being cancelled, while the provider answered
	}
	if lost {
		w.fail(ctx, j, ReasonProviderLostJob)
		return
	}
	w.record(ctx, j, st)
}

// startPoll returns a job that the provider has and the server that has it: the
// address cannot change while the job is unfinished.
func (w *Worker) startPoll(ctx context.Context, id job.ID) (*job.Job, string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	j, ok := w.loadFollowed(ctx, id)
	if !ok {
		return nil, "", false // cancelled since the pass started
	}
	server, err := w.cfg.Store.PrintServerURL(ctx)
	if err != nil {
		w.cfg.Logger.Error("load print server", "job_id", id, "error", err)
		return nil, "", false
	}
	return j, server, true
}

// loadFollowed loads a job that the worker still follows: not finished and not
// being cancelled. The caller holds the lock.
func (w *Worker) loadFollowed(ctx context.Context, id job.ID) (*job.Job, bool) {
	if _, busy := w.cancelling[id]; busy {
		return nil, false
	}
	j, err := w.cfg.Store.GetJob(ctx, id)
	if err != nil {
		w.cfg.Logger.Error("load job", "job_id", id, "error", err)
		return nil, false
	}
	return j, !j.Status.Terminal()
}

// record saves what the provider reported about a submitted job.
func (w *Worker) record(ctx context.Context, j *job.Job, st printing.JobStatus) {
	now := w.cfg.Now()
	switch st.State {
	case printing.JobPending:
		return
	case printing.JobProcessing:
		if j.Status == job.StatusSubmitted {
			if err := j.MarkPrinting(now); err == nil {
				w.save(ctx, j)
			}
		}
	case printing.JobCompleted:
		if err := j.Complete(now); err == nil {
			w.finish(ctx, j)
		}
	case printing.JobFailed:
		w.cfg.Logger.Warn("job failed at the provider", "job_id", j.ID, "message", st.Message)
		w.fail(ctx, j, ReasonPrinterError)
	case printing.JobCancelled:
		// Cancelled outside PrintHub, e.g. on the CUPS web interface.
		if err := j.Cancel(now); err == nil {
			w.finish(ctx, j)
		}
	}
}

// ErrNotCancellable is matched (with errors.Is) when a job can no longer be
// cancelled. It wraps job.ErrInvalidTransition.
var ErrNotCancellable = fmt.Errorf("%w: job cannot be cancelled", job.ErrInvalidTransition)

// Cancel cancels a job at the provider (if it was submitted) and in PrintHub.
// It never waits for another job, only for the provider to cancel this one.
func (w *Worker) Cancel(ctx context.Context, id job.ID) (*job.Job, error) {
	if err := w.lockForCancel(ctx, id); err != nil {
		return nil, err
	}
	defer w.mu.Unlock()

	j, err := w.cfg.Store.GetJob(ctx, id)
	if err != nil {
		return nil, err
	}
	if !job.CanTransition(j.Status, job.StatusCancelled) {
		return nil, ErrNotCancellable
	}
	if j.Status != job.StatusQueued {
		if err := w.cancelAtProvider(ctx, j); err != nil {
			return nil, err
		}
	}
	return w.saveCancelled(ctx, j)
}

// lockForCancel takes the lock when no other Cancel of the same job waits for
// the provider.
func (w *Worker) lockForCancel(ctx context.Context, id job.ID) error {
	for {
		w.mu.Lock()
		other, busy := w.cancelling[id]
		if !busy {
			return nil
		}
		w.mu.Unlock()
		select {
		case <-other:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// cancelAtProvider cancels a submitted job at its server. The caller holds the
// lock, which is released while the provider answers.
func (w *Worker) cancelAtProvider(ctx context.Context, j *job.Job) error {
	server, err := w.cfg.Store.PrintServerURL(ctx)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	w.cancelling[j.ID] = done
	w.mu.Unlock()

	err = w.cfg.Provider.Cancel(ctx, server, j.ProviderJobID)

	w.mu.Lock()
	delete(w.cancelling, j.ID)
	close(done)
	switch {
	case errors.Is(err, printing.ErrJobFinished):
		// Too late: the next pass records how it ended.
		return ErrNotCancellable
	case err != nil && !errors.Is(err, printing.ErrUnknownJob):
		return fmt.Errorf("cancel at provider: %w", err)
	}
	return nil
}

// saveCancelled records a cancellation, even when the caller is gone: the
// provider may have accepted it already.
func (w *Worker) saveCancelled(ctx context.Context, j *job.Job) (*job.Job, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	defer cancel()

	if err := j.Cancel(w.cfg.Now()); err != nil {
		return nil, err
	}
	if err := w.cfg.Store.SaveJob(ctx, j); err != nil {
		return nil, err
	}
	w.removeDocument(j.ID)
	w.cfg.Logger.Info("job cancelled", "job_id", j.ID)
	return j, nil
}

// CleanDocuments removes stored documents whose job is missing or finished:
// leftovers of a crash between storing an upload and saving its job. Call it
// before accepting uploads, so it never races with one in progress.
func (w *Worker) CleanDocuments(ctx context.Context) error {
	ids, err := w.cfg.Documents.IDs()
	if err != nil {
		return err
	}
	for _, id := range ids {
		j, err := w.cfg.Store.GetJob(ctx, job.ID(id))
		switch {
		case errors.Is(err, job.ErrNotFound), err == nil && j.Status.Terminal():
			w.removeDocument(job.ID(id))
			w.cfg.Logger.Info("removed orphan document", "job_id", id)
		case err != nil:
			return err
		}
	}
	return nil
}

func (w *Worker) fail(ctx context.Context, j *job.Job, reason string) {
	if err := j.Fail(reason, w.cfg.Now()); err != nil {
		w.cfg.Logger.Error("fail job", "job_id", j.ID, "error", err)
		return
	}
	w.finish(ctx, j)
}

// finish saves a job that reached a terminal status and removes its
// document, which is no longer needed.
func (w *Worker) finish(ctx context.Context, j *job.Job) {
	if !w.save(ctx, j) {
		return
	}
	w.removeDocument(j.ID)
	w.cfg.Logger.Info("job finished", "job_id", j.ID, "status", j.Status, "reason", j.FailureReason)
}

func (w *Worker) save(ctx context.Context, j *job.Job) bool {
	if err := w.cfg.Store.SaveJob(ctx, j); err != nil {
		w.cfg.Logger.Error("save job", "job_id", j.ID, "error", err)
		return false
	}
	return true
}

func (w *Worker) removeDocument(id job.ID) {
	if err := w.cfg.Documents.Remove(string(id)); err != nil {
		w.cfg.Logger.Error("remove document", "job_id", id, "error", err)
	}
}
