package job_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
)

var (
	testCapabilities = printer.Capabilities{
		ColorModes:   []printer.ColorMode{printer.ColorModeMonochrome},
		PaperSizes:   []printer.PaperSize{"A4"},
		Orientations: []printer.Orientation{printer.OrientationPortrait},
		MaxCopies:    5,
	}
	validOptions = printer.Options{
		Copies:      2,
		ColorMode:   printer.ColorModeMonochrome,
		PaperSize:   "A4",
		Orientation: printer.OrientationPortrait,
	}
)

// TestValidateRequest checks every combination of document, printer and
// options: each part reports its own problem, whatever the others report.
func TestValidateRequest(t *testing.T) {
	tooManyCopies := validOptions
	tooManyCopies.Copies = 6

	printers := []struct {
		name   string
		id     printer.ID
		p      *printer.Printer
		reason string
	}{
		{"online", "p", &printer.Printer{Status: printer.StatusOnline, Capabilities: testCapabilities}, ""},
		{"offline", "p", &printer.Printer{Status: printer.StatusOffline, Capabilities: testCapabilities}, "unavailable"},
		{"unreachable", "p", &printer.Printer{Status: printer.StatusServerUnreachable}, "unavailable"},
		{"unlinked", "p", &printer.Printer{Status: printer.StatusUnlinked}, "unavailable"},
		{"queue missing", "p", &printer.Printer{Status: printer.StatusQueueMissing}, "unavailable"},
		{"not found", "p", nil, "not_found"},
		{"not given", "", nil, "required"},
	}
	options := []struct {
		name    string
		options printer.Options
		problem string
	}{
		{"valid options", validOptions, ""},
		{"too many copies", tooManyCopies, ""},
		{"no options", printer.Options{}, "required"},
		{"unreadable options", printer.Options{}, "invalid_format"},
	}

	for _, documentProblem := range []string{"", "required", "not_pdf"} {
		for _, pr := range printers {
			for _, o := range options {
				var want []printer.FieldError
				if documentProblem != "" {
					want = append(want, printer.FieldError{Field: "file", Reason: documentProblem})
				}
				if pr.reason != "" {
					want = append(want, printer.FieldError{Field: "printerId", Reason: pr.reason})
				}
				if o.problem != "" {
					want = append(want, printer.FieldError{Field: "options", Reason: o.problem})
				}
				if o.name == "too many copies" && pr.name == "online" {
					want = append(want, printer.FieldError{Field: "copies", Reason: "out_of_range"})
				}

				got := job.ValidateRequest(job.Request{
					DocumentProblem: documentProblem,
					PrinterID:       pr.id,
					Options:         o.options,
					OptionsProblem:  o.problem,
				}, pr.p)

				if !slices.Equal(got, want) {
					t.Errorf("file %q, printer %s, %s: got %v, want %v", documentProblem, pr.name, o.name, got, want)
				}
			}
		}
	}
}

// onlineProvider answers that every queue is online. It calls asked first, to
// change what is registered while a job is being created.
type onlineProvider struct {
	printer.Provider // the job service never lists queues
	asked            func()
}

func (p onlineProvider) Simulated() bool { return true }

func (p onlineProvider) Inspect(context.Context, printer.Destination) (printer.QueueState, error) {
	p.asked()
	return printer.QueueState{Model: "M", Status: printer.StatusOnline, Capabilities: testCapabilities}, nil
}

// newTestService returns a service on a new database, whose only printer is "p".
func newTestService(t *testing.T, asked func(*store.Store), onQueued func(*store.Store)) (*job.Service, *store.Store) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "printhub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	err = errors.Join(
		st.SetPrintServerURL(ctx, "http://pi:631", time.Now()),
		st.CreatePrinter(ctx, "p", "Printer", "q", time.Now()),
	)
	if err != nil {
		t.Fatal(err)
	}
	printers := printer.NewRegistry(st, onlineProvider{asked: func() { asked(st) }})
	return job.NewService(st, printers, func() { onQueued(st) }), st
}

func TestCreateSavesTheJobThenWakesTheWorker(t *testing.T) {
	ctx := context.Background()
	woken := 0
	service, _ := newTestService(t, func(*store.Store) {}, func(st *store.Store) {
		woken++
		if _, err := st.GetJob(ctx, "j1"); err != nil {
			t.Errorf("the worker was woken before the job was saved: %v", err)
		}
	})
	doc := job.Document{Name: "a.pdf", SizeBytes: 9}

	j, err := service.Create(ctx, job.Request{
		ID: "j1", PrinterID: "p", Document: doc, Options: validOptions, CreatedBy: "maria",
	})
	if err != nil {
		t.Fatal(err)
	}

	if woken != 1 {
		t.Errorf("the worker was woken %d times, want 1", woken)
	}
	if j.ID != "j1" || j.Status != job.StatusQueued || j.CreatedBy != "maria" || j.Document != doc || j.Options != validOptions {
		t.Errorf("job = %+v", j)
	}
	if want := (job.PrinterSnapshot{ID: "p", Name: "Printer", Model: "M", Simulated: true}); j.Printer != want {
		t.Errorf("printer = %+v, want %+v", j.Printer, want)
	}
}

func TestCreateFailuresDoNotWakeTheWorker(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name      string
		printerID printer.ID
		asked     func(*store.Store) // runs while the job is being created
		reason    string             // "" when the failure is not the request's
	}{
		{"unknown printer", "nope", func(*store.Store) {}, "not_found"},
		{"printer changed meanwhile", "p", func(st *store.Store) {
			if err := st.UpdatePrinter(ctx, "p", "Printer", "other", time.Now()); err != nil {
				t.Error(err)
			}
		}, "unavailable"},
		{"save failure", "p", func(st *store.Store) { st.Close() }, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			service, st := newTestService(t, tt.asked, func(*store.Store) { t.Error("the worker was woken") })

			_, err := service.Create(ctx, job.Request{ID: "j1", PrinterID: tt.printerID, Options: validOptions})

			var invalid *job.RequestError
			if errors.As(err, &invalid) != (tt.reason != "") || err == nil {
				t.Fatalf("error = %v, want reason %q", err, tt.reason)
			}
			if tt.reason == "" {
				return
			}
			if want := []printer.FieldError{{Field: "printerId", Reason: tt.reason}}; !slices.Equal(invalid.Fields, want) {
				t.Errorf("fields = %v, want %v", invalid.Fields, want)
			}
			if _, err := st.GetJob(ctx, "j1"); !errors.Is(err, job.ErrNotFound) {
				t.Errorf("GetJob = %v, want ErrNotFound", err)
			}
		})
	}
}
