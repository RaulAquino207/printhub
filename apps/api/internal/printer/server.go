package printer

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrServerUnreachable means the print server is not configured or did not
// give a usable answer.
var ErrServerUnreachable = errors.New("print server unreachable")

// Server is the print server PrintHub uses.
type Server struct {
	URL       string // "" while not configured
	Simulated bool
}

// ServerQueue is a queue of the server and the printer linked to it, if any.
type ServerQueue struct {
	Queue
	LinkedTo *Config
}

// Simulated reports that the printers are not real hardware.
func (r *Registry) Simulated() bool { return r.provider.Simulated() }

// Server returns the configured print server.
func (r *Registry) Server(ctx context.Context) (Server, error) {
	url, err := r.store.PrintServerURL(ctx)
	if err != nil {
		return Server{}, err
	}
	return Server{URL: url, Simulated: r.provider.Simulated()}, nil
}

// SetServer changes the print server. It does not contact it, so the address
// can be saved while the server is off. It returns a *ValidationError, or
// ErrActiveJobs when the address changes with unfinished jobs: their IDs only
// mean something to the old server.
func (r *Registry) SetServer(ctx context.Context, rawURL string) (Server, error) {
	url, err := parseServerURL(rawURL)
	if err != nil {
		return Server{}, err
	}
	if err := r.store.SetPrintServerURL(ctx, url, time.Now()); err != nil {
		return Server{}, err
	}
	return r.Server(ctx)
}

// TestServer lists the queues at an address without saving it. It returns a
// *ValidationError or ErrServerUnreachable.
func (r *Registry) TestServer(ctx context.Context, rawURL string) ([]ServerQueue, error) {
	url, err := parseServerURL(rawURL)
	if err != nil {
		return nil, err
	}
	return r.queuesAt(ctx, url)
}

// Queues lists the queues of the configured server, or returns
// ErrServerUnreachable.
func (r *Registry) Queues(ctx context.Context) ([]ServerQueue, error) {
	url, err := r.store.PrintServerURL(ctx)
	if err != nil {
		return nil, err
	}
	if url == "" {
		return nil, fmt.Errorf("%w: not configured", ErrServerUnreachable)
	}
	return r.queuesAt(ctx, url)
}

func (r *Registry) queuesAt(ctx context.Context, url string) ([]ServerQueue, error) {
	askCtx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	found, err := r.provider.Queues(askCtx, url)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrServerUnreachable, err)
	}

	configs, err := r.store.ListPrinters(ctx)
	if err != nil {
		return nil, err
	}
	// CUPS ignores case in queue names.
	linked := make(map[string]*Config, len(configs))
	for _, cfg := range configs {
		linked[strings.ToLower(cfg.Destination.Queue)] = &cfg
	}
	queues := make([]ServerQueue, len(found))
	for i, q := range found {
		queues[i] = ServerQueue{Queue: q, LinkedTo: linked[strings.ToLower(q.Name)]}
	}
	return queues, nil
}
