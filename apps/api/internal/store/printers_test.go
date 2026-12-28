package store

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

const testURL = "http://pi:631"

// openPrinterStore opens a new database with the print server configured and
// the printers "a", linked to the queue "qa", and "b", without a link.
func openPrinterStore(t *testing.T) *Store {
	t.Helper()
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	t.Cleanup(func() { s.Close() })
	err := errors.Join(
		s.SetPrintServerURL(ctx, testURL, t0),
		s.CreatePrinter(ctx, "a", "Zebra", "qa", t0),
		s.CreatePrinter(ctx, "b", "abelha", "", t0),
	)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// newJobFor returns a queued job of a printer.
func newJobFor(id job.ID, printerID printer.ID) *job.Job {
	j := newJob(id, t0)
	j.Printer.ID = printerID
	return j
}

func TestPrintersArePersisted(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "printhub.db")
	s := openTestStore(t, path)
	if url, err := s.PrintServerURL(ctx); err != nil || url != "" {
		t.Errorf("new database: url = %q, %v; want none", url, err)
	}
	err := errors.Join(
		s.CreatePrinter(ctx, "a", "Zebra", "qa", t0),
		s.CreatePrinter(ctx, "b", "abelha", "", t0),
		s.CreatePrinter(ctx, "c", "Casa", "", t0), // many printers may have no link
		s.UpdatePrinter(ctx, "c", "Casa 2", "qc", at(1)),
		s.CreatePrinter(ctx, "d", "gone", "qd", t0),
		s.DeletePrinter(ctx, "d"),
		s.SetPrintServerURL(ctx, "http://old", t0),
		s.SetPrintServerURL(ctx, testURL, at(1)),
	)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()

	s = openTestStore(t, path)
	defer s.Close()
	want := []printer.Config{ // by name, ignoring case
		{ID: "b", Name: "abelha", Destination: printer.Destination{Server: testURL}},
		{ID: "c", Name: "Casa 2", Destination: printer.Destination{Server: testURL, Queue: "qc"}},
		{ID: "a", Name: "Zebra", Destination: printer.Destination{Server: testURL, Queue: "qa"}},
	}
	if got, err := s.ListPrinters(ctx); err != nil || !slices.Equal(got, want) {
		t.Errorf("printers = %+v, %v\nwant %+v", got, err, want)
	}
	if got, err := s.GetPrinter(ctx, "c"); err != nil || got != want[1] {
		t.Errorf("GetPrinter(c) = %+v, %v; want %+v", got, err, want[1])
	}
}

func TestMissingPrinter(t *testing.T) {
	ctx := context.Background()
	s := openPrinterStore(t)
	_, getErr := s.GetPrinter(ctx, "nope")
	for action, err := range map[string]error{
		"get":    getErr,
		"update": s.UpdatePrinter(ctx, "nope", "x", "q", t0),
		"delete": s.DeletePrinter(ctx, "nope"),
	} {
		if !errors.Is(err, printer.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", action, err)
		}
	}
}

func TestAQueueHasOnePrinter(t *testing.T) {
	ctx := context.Background()
	s := openPrinterStore(t)
	for _, queue := range []string{"qa", "QA"} { // see printer.QueueKey
		if err := s.CreatePrinter(ctx, "c", "C", queue, t0); !errors.Is(err, printer.ErrQueueTaken) {
			t.Errorf("create with %s: err = %v, want ErrQueueTaken", queue, err)
		}
		if err := s.UpdatePrinter(ctx, "b", "B", queue, t0); !errors.Is(err, printer.ErrQueueTaken) {
			t.Errorf("update to %s: err = %v, want ErrQueueTaken", queue, err)
		}
	}
	if err := s.UpdatePrinter(ctx, "a", "Renamed", "qa", t0); err != nil {
		t.Errorf("keeping its own queue: %v", err)
	}
	for id, queue := range map[printer.ID]string{"upper": "Área", "lower": "área"} { // two queues
		if err := s.CreatePrinter(ctx, id, "New", queue, t0); err != nil {
			t.Errorf("create with %s: %v", queue, err)
		}
	}

	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { errs[i] = s.CreatePrinter(ctx, printer.ID(rune('0'+i)), "New", "wanted", t0) })
	}
	wg.Wait()
	created := 0
	for _, err := range errs {
		if err == nil {
			created++
		} else if !errors.Is(err, printer.ErrQueueTaken) {
			t.Errorf("err = %v, want ErrQueueTaken", err)
		}
	}
	if created != 1 {
		t.Errorf("%d printers got the queue, want 1", created)
	}
}

// TestUnfinishedJobsKeepTheirDestination tries every change with a job of
// printer "a" in every status.
func TestUnfinishedJobsKeepTheirDestination(t *testing.T) {
	ctx := context.Background()
	changes := []struct {
		name   string
		do     func(s *Store) error
		breaks bool // takes the destination away from the jobs of "a"
	}{
		{"link to another queue", func(s *Store) error { return s.UpdatePrinter(ctx, "a", "Zebra", "other", t0) }, true},
		{"unlink", func(s *Store) error { return s.UpdatePrinter(ctx, "a", "Zebra", "", t0) }, true},
		{"delete", func(s *Store) error { return s.DeletePrinter(ctx, "a") }, true},
		{"change the server", func(s *Store) error { return s.SetPrintServerURL(ctx, "http://new", t0) }, true},
		{"rename", func(s *Store) error { return s.UpdatePrinter(ctx, "a", "Renamed", "qa", t0) }, false},
		{"same queue in another case", func(s *Store) error { return s.UpdatePrinter(ctx, "a", "Renamed", "QA", t0) }, false},
		{"save the same server", func(s *Store) error { return s.SetPrintServerURL(ctx, testURL, t0) }, false},
		{"link another printer", func(s *Store) error { return s.UpdatePrinter(ctx, "b", "abelha", "other", t0) }, false},
		{"delete another printer", func(s *Store) error { return s.DeletePrinter(ctx, "b") }, false},
	}
	s := openPrinterStore(t)
	for _, status := range []job.Status{
		job.StatusQueued, job.StatusProcessing, job.StatusSubmitted, job.StatusPrinting,
		job.StatusCompleted, job.StatusFailed, job.StatusCancelled,
	} {
		for _, change := range changes {
			reset(t, s)
			j := newJobFor("j1", "a")
			j.Status = status
			saveJobs(t, s, j)
			before, err := s.ListPrinters(ctx)
			if err != nil {
				t.Fatal(err)
			}

			err = change.do(s)

			refused := change.breaks && !status.Terminal()
			if errors.Is(err, printer.ErrActiveJobs) != refused || (err != nil && !refused) {
				t.Errorf("%s, job %s: err = %v, want refused: %v", change.name, status, err, refused)
			}
			after, err := s.ListPrinters(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if refused && !slices.Equal(before, after) {
				t.Errorf("%s, job %s: refused, but changed %+v to %+v", change.name, status, before, after)
			}
			if _, err := s.GetJob(ctx, "j1"); err != nil {
				t.Errorf("%s, job %s: the job is gone: %v", change.name, status, err)
			}
		}
	}
}

// "Área" and "área" are two queues; see printer.QueueKey.
func TestUnfinishedJobsKeepAnAccentedQueue(t *testing.T) {
	ctx := context.Background()
	s := openPrinterStore(t)
	if err := s.UpdatePrinter(ctx, "a", "Zebra", "Área", t0); err != nil {
		t.Fatal(err)
	}
	saveJobs(t, s, newJobFor("j1", "a"))

	if err := s.UpdatePrinter(ctx, "a", "Zebra", "área", t0); !errors.Is(err, printer.ErrActiveJobs) {
		t.Errorf("link to área: err = %v, want ErrActiveJobs", err)
	}
	if err := s.UpdatePrinter(ctx, "a", "Zebra", "ÁREA", t0); err != nil {
		t.Errorf("same queue in another case: %v", err)
	}
}

// reset puts the printers and the server back as openPrinterStore leaves them,
// without jobs.
func reset(t *testing.T, s *Store) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.db.Exec(`DELETE FROM jobs; DELETE FROM printers`); err != nil {
		t.Fatal(err)
	}
	err := errors.Join(
		s.SetPrintServerURL(ctx, testURL, t0),
		s.CreatePrinter(ctx, "a", "Zebra", "qa", t0),
		s.CreatePrinter(ctx, "b", "abelha", "", t0),
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreateJobNeedsTheCheckedDestination(t *testing.T) {
	ctx := context.Background()
	s := openPrinterStore(t)
	checked := printer.Destination{Server: testURL, Queue: "qa"}
	for name, change := range map[string]func() error{
		"deleted":       func() error { return s.DeletePrinter(ctx, "a") },
		"unlinked":      func() error { return s.UpdatePrinter(ctx, "a", "Zebra", "", t0) },
		"other queue":   func() error { return s.UpdatePrinter(ctx, "a", "Zebra", "other", t0) },
		"other server":  func() error { return s.SetPrintServerURL(ctx, "http://new", t0) },
		"nothing":       func() error { return nil },
		"only the name": func() error { return s.UpdatePrinter(ctx, "a", "Renamed", "QA", t0) },
	} {
		reset(t, s)
		if err := change(); err != nil {
			t.Fatal(err)
		}
		err := s.CreateJob(ctx, newJobFor("j1", "a"), checked)
		_, getErr := s.GetJob(ctx, "j1")

		if name == "nothing" || name == "only the name" {
			if err != nil || getErr != nil {
				t.Errorf("changed %s: err = %v, saved: %v; want a job", name, err, getErr)
			}
		} else if !errors.Is(err, job.ErrPrinterChanged) || !errors.Is(getErr, job.ErrNotFound) {
			t.Errorf("changed: %s: err = %v, saved: %v; want ErrPrinterChanged and no job", name, err, getErr)
		}
	}
}

// Whoever is first wins: a job never waits for a printer that is gone.
func TestCreateJobRacesWithDelete(t *testing.T) {
	ctx := context.Background()
	s := openPrinterStore(t)
	for range 50 {
		reset(t, s)
		var createErr, deleteErr error
		var wg sync.WaitGroup
		wg.Go(func() {
			createErr = s.CreateJob(ctx, newJobFor("j1", "a"), printer.Destination{Server: testURL, Queue: "qa"})
		})
		wg.Go(func() { deleteErr = s.DeletePrinter(ctx, "a") })
		wg.Wait()

		jobWon := createErr == nil && errors.Is(deleteErr, printer.ErrActiveJobs)
		deleteWon := deleteErr == nil && errors.Is(createErr, job.ErrPrinterChanged)
		if jobWon == deleteWon {
			t.Fatalf("create: %v, delete: %v; want exactly one to win", createErr, deleteErr)
		}
	}
}
