package job

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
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

				got := ValidateRequest(Request{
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

// memoryStore is the smallest Store: *store.Store cannot be used here, because
// it imports this package.
type memoryStore struct {
	saved []*Job
	to    printer.Destination
	err   error
}

func (m *memoryStore) CreateJob(_ context.Context, j *Job, to printer.Destination) error {
	if m.err != nil {
		return m.err
	}
	m.saved, m.to = append(m.saved, j), to
	return nil
}

var testDestination = printer.Destination{Server: "http://pi:631", Queue: "q"}

// onePrinter is the registry of one online printer, "p".
type onePrinter struct{}

func (onePrinter) Get(_ context.Context, id printer.ID) (printer.Printer, error) {
	if id != "p" {
		return printer.Printer{}, printer.ErrNotFound
	}
	return printer.Printer{
		Config:       printer.Config{ID: "p", Name: "Printer", Destination: testDestination},
		Status:       printer.StatusOnline,
		Capabilities: testCapabilities,
		Simulated:    true,
	}, nil
}

func newTestService(store Store, onQueued func()) *Service {
	return NewService(store, onePrinter{}, onQueued)
}

func TestCreateSavesTheJobThenWakesTheWorker(t *testing.T) {
	store := &memoryStore{}
	savedWhenQueued := -1
	service := newTestService(store, func() { savedWhenQueued = len(store.saved) })
	doc := Document{Name: "a.pdf", SizeBytes: 9}

	j, err := service.Create(context.Background(), Request{
		ID: "j1", PrinterID: "p", Document: doc, Options: validOptions, CreatedBy: "maria",
	})
	if err != nil {
		t.Fatal(err)
	}

	if savedWhenQueued != 1 || store.saved[0] != j {
		t.Fatalf("saved %v, %d of them before waking the worker; want the new job, 1", store.saved, savedWhenQueued)
	}
	if store.to != testDestination {
		t.Errorf("destination = %v, want %v", store.to, testDestination)
	}
	if j.ID != "j1" || j.Status != StatusQueued || j.CreatedBy != "maria" || j.Document != doc || j.Options != validOptions {
		t.Errorf("job = %+v", j)
	}
	if want := (PrinterSnapshot{ID: "p", Name: "Printer", Simulated: true}); j.Printer != want {
		t.Errorf("printer = %+v, want %+v", j.Printer, want)
	}
}

func TestCreateFailuresDoNotWakeTheWorker(t *testing.T) {
	diskFull := errors.New("disk full")
	notQueued := func() { t.Error("the worker was woken") }
	valid := Request{ID: "j1", PrinterID: "p", Options: validOptions}

	t.Run("invalid request", func(t *testing.T) {
		store := &memoryStore{}
		invalid := valid
		invalid.PrinterID = "nope"

		_, err := newTestService(store, notQueued).Create(context.Background(), invalid)

		var requestErr *RequestError
		want := []printer.FieldError{{Field: "printerId", Reason: ReasonNotFound}}
		if !errors.As(err, &requestErr) || !slices.Equal(requestErr.Fields, want) {
			t.Errorf("error = %v, want fields %v", err, want)
		}
		if len(store.saved) != 0 {
			t.Error("a job was saved")
		}
	})

	t.Run("printer changed meanwhile", func(t *testing.T) {
		_, err := newTestService(&memoryStore{err: ErrPrinterChanged}, notQueued).Create(context.Background(), valid)

		var requestErr *RequestError
		want := []printer.FieldError{{Field: "printerId", Reason: ReasonUnavailable}}
		if !errors.As(err, &requestErr) || !slices.Equal(requestErr.Fields, want) {
			t.Errorf("error = %v, want fields %v", err, want)
		}
	})

	t.Run("save failure", func(t *testing.T) {
		_, err := newTestService(&memoryStore{err: diskFull}, notQueued).Create(context.Background(), valid)
		if !errors.Is(err, diskFull) {
			t.Errorf("error = %v, want %v", err, diskFull)
		}
	})
}
