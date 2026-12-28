package job

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing/mock"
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
		{"unknown status", "p", &printer.Printer{Status: printer.StatusUnknown}, "unavailable"},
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
	err   error
}

func (m *memoryStore) SaveJob(_ context.Context, j *Job) error {
	if m.err != nil {
		return m.err
	}
	m.saved = append(m.saved, j)
	return nil
}

func newTestService(store Store, onQueued func()) *Service {
	provider := mock.New(mock.Printer{Destination: "q", Status: printer.StatusOnline, Capabilities: testCapabilities})
	printers := printer.NewRegistry([]printer.Config{{ID: "p", Name: "Printer", Destination: "q", Simulated: true}}, provider)
	return NewService(store, printers, onQueued)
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

	t.Run("save failure", func(t *testing.T) {
		_, err := newTestService(&memoryStore{err: diskFull}, notQueued).Create(context.Background(), valid)
		if !errors.Is(err, diskFull) {
			t.Errorf("error = %v, want %v", err, diskFull)
		}
	})
}
