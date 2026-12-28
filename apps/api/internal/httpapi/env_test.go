package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
	"github.com/RaulAquino207/printhub/apps/api/internal/document"
	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing/mock"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
	"github.com/RaulAquino207/printhub/apps/api/internal/worker"
)

const (
	testServer   = "http://pi:631"
	testOrigin   = "http://localhost:3000"
	testUsername = "maria"
	testPassword = "correct horse"
	testMaxBytes = 1024
)

// testProvider simulates the printers. Cancelling fails with cancelErr and
// listing the queues with queuesErr, if set.
type testProvider struct {
	*mock.Provider
	cancelErr error
	queuesErr error
}

func (p *testProvider) Queues(ctx context.Context, server string) ([]printer.Queue, error) {
	if p.queuesErr != nil {
		return nil, p.queuesErr
	}
	return p.Provider.Queues(ctx, server)
}

func (p *testProvider) Cancel(ctx context.Context, server, id string) error {
	if p.cancelErr != nil {
		return p.cancelErr
	}
	return p.Provider.Cancel(ctx, server, id)
}

// testEnv is the API on a temporary database and folder, with simulated
// printers: "mono" is online, "off" is offline, the queue of "lost" does not exist and
// "unlinked" has no queue. The worker is not running, so jobs only change when a
// test changes them.
type testEnv struct {
	router http.Handler
	// signedIn is router with every request sent by the web app for testUsername.
	signedIn http.Handler
	token    string

	store    *store.Store
	provider *testProvider
	printers *printer.Registry
	docs     *document.Storage
	docsDir  string
	jobs     *job.Service
	notified int // how many times the worker was woken
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	env := &testEnv{docsDir: filepath.Join(dir, "documents")}

	var err error
	if env.store, err = store.Open(ctx, filepath.Join(dir, "printhub.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { env.store.Close() })
	if env.docs, err = document.NewStorage(env.docsDir, testMaxBytes); err != nil {
		t.Fatal(err)
	}

	env.provider = &testProvider{Provider: mock.New(
		mock.Printer{
			Queue:  printer.Queue{Name: "q-mono", Description: "Office", Model: "M"},
			Status: printer.StatusOnline,
			Capabilities: printer.Capabilities{
				ColorModes:   []printer.ColorMode{printer.ColorModeMonochrome},
				PaperSizes:   []printer.PaperSize{"A4"},
				Orientations: []printer.Orientation{printer.OrientationPortrait},
				PageRanges:   true,
				MaxCopies:    5,
			},
		},
		mock.Printer{Queue: printer.Queue{Name: "q-off"}, Status: printer.StatusOffline},
	)}
	env.printers = printer.NewRegistry(env.store, env.provider)
	if err := env.store.SetPrintServerURL(ctx, testServer, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		id          printer.ID
		name, queue string
	}{
		{"mono", "Mono", "q-mono"},
		{"off", "Off", "q-off"},
		{"lost", "Lost", "q-lost"},
		{"unlinked", "Unlinked", ""},
	} {
		if err := env.store.CreatePrinter(ctx, p.id, p.name, p.queue, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	logger := slog.New(slog.DiscardHandler)
	printWorker := worker.New(worker.Config{
		Store:     env.store,
		Printers:  env.printers,
		Provider:  env.provider,
		Documents: env.docs,
		Logger:    logger,
		Interval:  time.Hour,
	})
	env.jobs = job.NewService(env.store, env.printers, func() { env.notified++ })
	sessions := auth.NewService(env.store)
	env.token = signInTestUser(t, env.store, sessions)

	env.router = NewRouter(Dependencies{
		Logger:      logger,
		CORSOrigins: []string{testOrigin},
		Printers:    env.printers,
		Store:       env.store,
		Jobs:        env.jobs,
		Documents:   env.docs,
		Worker:      printWorker,
		Auth:        sessions,
	})
	env.signedIn = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		withCookie(env.token)(r)
		withCSRF(r)
		env.router.ServeHTTP(w, r)
	})
	return env
}

// signInTestUser returns a session token. The account is saved with the cheapest
// hash instead of through first access, which is slow on purpose.
func signInTestUser(t *testing.T, st *store.Store, sessions *auth.Service) string {
	t.Helper()
	ctx := context.Background()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := st.CreateFirstAccount(ctx, testUsername, string(hash), "unused", now, now); err != nil {
		t.Fatal(err)
	}
	token, _, err := sessions.Login(ctx, "", testUsername, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (e *testEnv) storedFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(e.docsDir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func (e *testEnv) savedJobs(t *testing.T) []*job.Job {
	t.Helper()
	jobs, err := e.store.ListJobs(context.Background(), nil, -1)
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}

func (e *testEnv) saveJob(t *testing.T, j *job.Job) {
	t.Helper()
	if err := e.store.SaveJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
}
