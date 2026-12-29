package printer

import (
	"context"
	"crypto/rand"
	"errors"
	"sync"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
)

// answerTimeout bounds how long a screen waits for the print server, however
// many printers there are.
const answerTimeout = 3 * time.Second

var (
	// ErrNotFound is returned when no printer is registered with the given ID.
	ErrNotFound = errors.New("printer not found")
	// ErrQueueTaken means another printer is already linked to the queue.
	ErrQueueTaken = errors.New("queue already linked to another printer")
	// ErrActiveJobs means unfinished jobs depend on what would change.
	ErrActiveJobs = errors.New("there are unfinished jobs")
)

// Store keeps the registered printers and the print server. *store.Store
// satisfies it. The methods that would leave an unfinished job without its
// destination return ErrActiveJobs.
type Store interface {
	PrintServerURL(ctx context.Context) (string, error)
	SetPrintServerURL(ctx context.Context, url string, now time.Time) error

	ListPrinters(ctx context.Context) ([]Config, error)
	GetPrinter(ctx context.Context, id ID) (Config, error)
	CreatePrinter(ctx context.Context, id ID, name, queue string, now time.Time) error
	UpdatePrinter(ctx context.Context, id ID, name, queue string, now time.Time) error
	DeletePrinter(ctx context.Context, id ID) error

	SetPrinterPhoto(ctx context.Context, id ID, contentType string, data []byte, now time.Time) (version string, err error)
	PrinterPhoto(ctx context.Context, id ID) (Photo, error)
	DeletePrinterPhoto(ctx context.Context, id ID) error
}

// Queue is a queue found on a print server.
type Queue struct {
	Name        string
	Description string
	Model       string
}

// QueueState is what a print server reports about one queue.
type QueueState struct {
	Model        string
	Status       Status // StatusOnline or StatusOffline
	Capabilities Capabilities
}

// Provider asks print servers about their queues. It is defined here, where it
// is consumed; implementations (mock, CUPS) live in their own packages and
// satisfy it implicitly.
type Provider interface {
	Queues(ctx context.Context, server string) ([]Queue, error)
	// Inspect returns printing.ErrQueueNotFound when the server answers that it
	// does not have the queue. Any other error means there was no usable answer.
	Inspect(ctx context.Context, d Destination) (QueueState, error)
	// Simulated reports that its queues are not real hardware.
	Simulated() bool
}

// Registry combines the registered printers with the state reported by a
// Provider.
type Registry struct {
	store    Store
	provider Provider
	// decoding lets one photo at a time use memory; see maxPhotoPixels.
	decoding sync.Mutex
}

// NewRegistry returns a Registry of the printers in store.
func NewRegistry(store Store, provider Provider) *Registry {
	return &Registry{store: store, provider: provider}
}

// List returns every registered printer with its current state.
func (r *Registry) List(ctx context.Context) ([]Printer, error) {
	configs, err := r.store.ListPrinters(ctx)
	if err != nil {
		return nil, err
	}
	printers := r.describeAll(ctx, configs)
	// Cancelled by the caller: the states only say that nobody waited for them.
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return printers, nil
}

// Get returns the printer with the given ID, or ErrNotFound. It waits as long
// as the provider does: jobs depend on the answer.
func (r *Registry) Get(ctx context.Context, id ID) (Printer, error) {
	cfg, err := r.store.GetPrinter(ctx, id)
	if err != nil {
		return Printer{}, err
	}
	return r.describe(ctx, cfg), nil
}

// Create registers a printer, linked to queue unless it is "". It returns a
// *ValidationError or ErrQueueTaken when it cannot.
func (r *Registry) Create(ctx context.Context, name, queue string) (Printer, error) {
	name, err := validate(name, queue)
	if err != nil {
		return Printer{}, err
	}
	id := ID(rand.Text())
	if err := r.store.CreatePrinter(ctx, id, name, queue, time.Now()); err != nil {
		return Printer{}, err
	}
	return r.saved(ctx, id)
}

// Update replaces the name and the link of a printer; queue "" unlinks it. It
// returns a *ValidationError, ErrNotFound, ErrQueueTaken or, when the link
// changes, ErrActiveJobs.
func (r *Registry) Update(ctx context.Context, id ID, name, queue string) (Printer, error) {
	name, err := validate(name, queue)
	if err != nil {
		return Printer{}, err
	}
	if err := r.store.UpdatePrinter(ctx, id, name, queue, time.Now()); err != nil {
		return Printer{}, err
	}
	return r.saved(ctx, id)
}

// Delete removes a printer and its photo, or returns ErrNotFound or
// ErrActiveJobs. Its finished jobs stay.
func (r *Registry) Delete(ctx context.Context, id ID) error {
	return r.store.DeletePrinter(ctx, id)
}

func (r *Registry) saved(ctx context.Context, id ID) (Printer, error) {
	cfg, err := r.store.GetPrinter(ctx, id)
	if err != nil {
		return Printer{}, err
	}
	return r.describeAll(ctx, []Config{cfg})[0], nil
}

// describeAll asks about all printers at once and answers within answerTimeout.
func (r *Registry) describeAll(ctx context.Context, configs []Config) []Printer {
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()

	printers := make([]Printer, len(configs))
	var wg sync.WaitGroup
	for i, cfg := range configs {
		wg.Go(func() { printers[i] = r.describe(ctx, cfg) })
	}
	wg.Wait()
	return printers
}

// describe asks the provider for the printer's state. A failure becomes a
// status, so one unreachable printer cannot break the whole list.
func (r *Registry) describe(ctx context.Context, cfg Config) Printer {
	p := Printer{Config: cfg, Simulated: r.provider.Simulated()}
	switch {
	case cfg.Destination.Queue == "":
		p.Status = StatusUnlinked
		return p
	case cfg.Destination.Server == "":
		p.Status = StatusServerUnreachable
		return p
	}

	state, err := r.provider.Inspect(ctx, cfg.Destination)
	switch {
	case errors.Is(err, printing.ErrQueueNotFound):
		p.Status = StatusQueueMissing
	case err != nil:
		p.Status = StatusServerUnreachable
	default:
		p.Status, p.Model, p.Capabilities = state.Status, state.Model, state.Capabilities
	}
	return p
}
