package cups

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/OpenPrinting/goipp"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
	"github.com/RaulAquino207/printhub/apps/api/internal/worker"
)

// Compile-time checks: the CUPS provider fits both consumers.
var (
	_ printer.Provider = (*Provider)(nil)
	_ worker.Provider  = (*Provider)(nil)
)

func TestCapabilitiesFrom(t *testing.T) {
	a := attrs{
		goipp.MakeAttr("print-color-mode-supported", goipp.TagKeyword, goipp.String("monochrome"), goipp.String("color")),
		goipp.MakeAttr("media-supported", goipp.TagKeyword,
			goipp.String("iso_a4_210x297mm"), goipp.String("na_letter_8.5x11in"), goipp.String("om_custom_1x1in")),
		goipp.MakeAttr("orientation-requested-supported", goipp.TagEnum, goipp.Integer(3), goipp.Integer(4), goipp.Integer(5)),
		goipp.MakeAttr("sides-supported", goipp.TagKeyword, goipp.String("one-sided"), goipp.String("two-sided-long-edge")),
		goipp.MakeAttr("copies-supported", goipp.TagRange, goipp.Range{Lower: 1, Upper: 9999}),
		goipp.MakeAttr("page-ranges-supported", goipp.TagBoolean, goipp.Boolean(true)),
	}

	c := capabilitiesFrom(a)

	want := printer.Capabilities{
		ColorModes:   []printer.ColorMode{printer.ColorModeColor, printer.ColorModeMonochrome},
		PaperSizes:   []printer.PaperSize{"A4", "Letter"}, // unknown media ignored
		Orientations: []printer.Orientation{printer.OrientationPortrait, printer.OrientationLandscape},
		Duplex:       true,
		PageRanges:   true,
		MaxCopies:    9999,
	}
	if !slices.Equal(c.ColorModes, want.ColorModes) || !slices.Equal(c.PaperSizes, want.PaperSizes) ||
		!slices.Equal(c.Orientations, want.Orientations) || c.Duplex != want.Duplex ||
		c.PageRanges != want.PageRanges || c.MaxCopies != want.MaxCopies {
		t.Errorf("capabilities = %+v\nwant %+v", c, want)
	}
}

func TestCapabilitiesDefaults(t *testing.T) {
	// A queue that reports almost nothing: monochrome, one copy, both orientations.
	c := capabilitiesFrom(attrs{})

	if !slices.Equal(c.ColorModes, []printer.ColorMode{printer.ColorModeMonochrome}) ||
		c.MaxCopies != 1 || len(c.Orientations) != 2 || c.Duplex || c.PageRanges {
		t.Errorf("capabilities = %+v", c)
	}
}

func TestJobAttributes(t *testing.T) {
	got := attrs(jobAttributes(printer.Options{
		Copies:      3,
		ColorMode:   printer.ColorModeColor,
		PaperSize:   "Letter",
		Orientation: printer.OrientationLandscape,
		Duplex:      true,
		PageRanges:  "1-3, 7",
	}))

	if n, _ := got.int("copies"); n != 3 {
		t.Errorf("copies = %d", n)
	}
	for name, want := range map[string]string{
		"print-color-mode": "color",
		"media":            "na_letter_8.5x11in",
		"sides":            "two-sided-long-edge",
	} {
		if v := got.string(name); v != want {
			t.Errorf("%s = %q, want %q", name, v, want)
		}
	}
	if o, _ := got.int("orientation-requested"); o != orientationLandscape {
		t.Errorf("orientation-requested = %d", o)
	}
	ranges := got.values("page-ranges")
	if len(ranges) != 2 || ranges[0].V != (goipp.Range{Lower: 1, Upper: 3}) || ranges[1].V != (goipp.Range{Lower: 7, Upper: 7}) {
		t.Errorf("page-ranges = %v", ranges)
	}
}

// startCUPS runs a server that answers every IPP request with what answer
// puts in the response, and returns its address.
func startCUPS(t *testing.T, answer func(r *http.Request, req, resp *goipp.Message)) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req goipp.Message
		if err := req.Decode(r.Body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		io.Copy(io.Discard, r.Body) // the document, for Print-Job
		resp := goipp.NewResponse(goipp.DefaultVersion, goipp.StatusOk, req.RequestID)
		answer(r, &req, resp)
		w.Header().Set("Content-Type", goipp.ContentType)
		resp.Encode(w)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// fakeCUPS answers every IPP request with the given status and job attributes.
func fakeCUPS(t *testing.T, status goipp.Status, job goipp.Attributes) string {
	t.Helper()
	return startCUPS(t, func(_ *http.Request, _, resp *goipp.Message) {
		resp.Code = goipp.Code(status)
		resp.Job = job
	})
}

func TestQueues(t *testing.T) {
	ctx := context.Background()
	server := startCUPS(t, func(_ *http.Request, _, resp *goipp.Message) {
		resp.Groups = goipp.Groups{
			{Tag: goipp.TagOperationGroup, Attrs: resp.Operation},
			{Tag: goipp.TagPrinterGroup, Attrs: goipp.Attributes{
				goipp.MakeAttr("printer-name", goipp.TagName, goipp.String("laser")),
				goipp.MakeAttr("printer-info", goipp.TagText, goipp.String("Office laser")),
				goipp.MakeAttr("printer-make-and-model", goipp.TagText, goipp.String("HP M1132")),
			}},
			{Tag: goipp.TagPrinterGroup, Attrs: goipp.Attributes{
				goipp.MakeAttr("printer-name", goipp.TagName, goipp.String("bare")),
			}},
		}
	})
	want := []printer.Queue{{Name: "laser", Description: "Office laser", Model: "HP M1132"}, {Name: "bare"}}
	if got, err := New(false).Queues(ctx, server); err != nil || !slices.Equal(got, want) {
		t.Errorf("Queues = %v, %v; want %v", got, err, want)
	}

	// A server without queues answers "not found": it is working.
	if got, err := New(false).Queues(ctx, fakeCUPS(t, goipp.StatusErrorNotFound, nil)); err != nil || len(got) != 0 {
		t.Errorf("no queues: %v, %v; want none and no error", got, err)
	}
	if _, err := New(false).Queues(ctx, fakeCUPS(t, goipp.StatusErrorForbidden, nil)); err == nil {
		t.Error("forbidden: want an error")
	}
}

func TestInspect(t *testing.T) {
	const idle, processing, stopped = 3, 4, 5
	for _, tt := range []struct {
		state     int
		accepting bool
		want      printer.Status
	}{
		{idle, true, printer.StatusOnline},
		{processing, true, printer.StatusOnline},
		{stopped, true, printer.StatusOffline},
		{idle, false, printer.StatusOffline},
		{stopped, false, printer.StatusOffline},
	} {
		server := startCUPS(t, func(_ *http.Request, _, resp *goipp.Message) {
			resp.Printer = goipp.Attributes{
				goipp.MakeAttr("printer-state", goipp.TagEnum, goipp.Integer(tt.state)),
				goipp.MakeAttr("printer-is-accepting-jobs", goipp.TagBoolean, goipp.Boolean(tt.accepting)),
				goipp.MakeAttr("printer-make-and-model", goipp.TagText, goipp.String("HP M1132")),
				goipp.MakeAttr("copies-supported", goipp.TagRange, goipp.Range{Lower: 1, Upper: 7}),
			}
		})
		got, err := New(false).Inspect(context.Background(), printer.Destination{Server: server, Queue: "q"})
		if err != nil || got.Status != tt.want || got.Model != "HP M1132" || got.Capabilities.MaxCopies != 7 {
			t.Errorf("state %d, accepting %v: %+v, %v; want %s", tt.state, tt.accepting, got, err, tt.want)
		}
	}

	for status, missing := range map[goipp.Status]bool{goipp.StatusErrorNotFound: true, goipp.StatusErrorForbidden: false} {
		_, err := New(false).Inspect(context.Background(), printer.Destination{Server: fakeCUPS(t, status, nil), Queue: "q"})
		if err == nil || errors.Is(err, printing.ErrQueueNotFound) != missing {
			t.Errorf("%v: err = %v; want ErrQueueNotFound: %v", status, err, missing)
		}
	}
}

// Queue names may have characters that mean something in a URL.
func TestQueueNameIsEscaped(t *testing.T) {
	const queue, escaped = "50%?é", "/printers/50%25%3F%C3%A9"
	server := startCUPS(t, func(r *http.Request, req, _ *goipp.Message) {
		if r.URL.EscapedPath() != escaped {
			t.Errorf("path = %s, want %s", r.URL.EscapedPath(), escaped)
		}
		if got, want := attrs(req.Operation).string("printer-uri"), "ipp://"+r.Host+escaped; got != want {
			t.Errorf("printer-uri = %s, want %s", got, want)
		}
	})
	to := printer.Destination{Server: server, Queue: queue}
	New(false).Inspect(context.Background(), to)
	New(false).Submit(context.Background(), to, strings.NewReader(""), printer.Options{})

	if got := ippURI("https://pi", "/"); got != "ipps://pi/" {
		t.Errorf("ippURI = %q, want ipps", got)
	}
}

func TestErrorMapping(t *testing.T) {
	ctx := context.Background()
	doc := func() io.Reader { return strings.NewReader("%PDF-1.7") }

	if _, err := New(false).Submit(ctx, printer.Destination{Server: fakeCUPS(t, goipp.StatusErrorNotAcceptingJobs, nil), Queue: "q"}, doc(), printer.Options{}); !errors.Is(err, printing.ErrPrinterUnavailable) {
		t.Errorf("not accepting jobs: err = %v", err)
	}
	if _, err := New(false).JobStatus(ctx, fakeCUPS(t, goipp.StatusErrorNotFound, nil), "1"); !errors.Is(err, printing.ErrUnknownJob) {
		t.Errorf("job not found: err = %v", err)
	}
	if err := New(false).Cancel(ctx, fakeCUPS(t, goipp.StatusErrorNotPossible, nil), "1"); !errors.Is(err, printing.ErrJobFinished) {
		t.Errorf("cancel finished job: err = %v", err)
	}
	if _, err := New(false).JobStatus(ctx, fakeCUPS(t, goipp.StatusOk, nil), "not-a-number"); !errors.Is(err, printing.ErrUnknownJob) {
		t.Errorf("malformed job id: err = %v", err)
	}
	if _, err := New(false).Submit(ctx, printer.Destination{Server: fakeCUPS(t, goipp.StatusErrorForbidden, nil), Queue: "q"}, doc(), printer.Options{}); err == nil || errors.Is(err, printing.ErrPrinterUnavailable) {
		t.Errorf("forbidden: err = %v, want a generic error", err)
	}
}

// Jobs from before the address was in the database end instead of being asked
// about forever.
func TestJobsWithoutAServerAreUnknown(t *testing.T) {
	if _, err := New(false).JobStatus(context.Background(), "", "1"); !errors.Is(err, printing.ErrUnknownJob) {
		t.Errorf("JobStatus: err = %v, want ErrUnknownJob", err)
	}
	if err := New(false).Cancel(context.Background(), "", "1"); !errors.Is(err, printing.ErrUnknownJob) {
		t.Errorf("Cancel: err = %v, want ErrUnknownJob", err)
	}
}

func TestJobStateMapping(t *testing.T) {
	tests := map[int]printing.JobState{
		3: printing.JobPending, 4: printing.JobPending,
		5: printing.JobProcessing, 6: printing.JobProcessing,
		7: printing.JobCancelled, 8: printing.JobFailed, 9: printing.JobCompleted,
	}
	for state, want := range tests {
		server := fakeCUPS(t, goipp.StatusOk, goipp.Attributes{
			goipp.MakeAttr("job-state", goipp.TagEnum, goipp.Integer(state)),
			goipp.MakeAttr("job-state-message", goipp.TagText, goipp.String("details")),
		})
		st, err := New(false).JobStatus(context.Background(), server, "1")
		if err != nil || st.State != want || st.Message != "details" {
			t.Errorf("job-state %d: %+v, %v; want %s", state, st, err, want)
		}
	}
}

func TestSubmitReturnsJobID(t *testing.T) {
	server := fakeCUPS(t, goipp.StatusOk, goipp.Attributes{goipp.MakeAttr("job-id", goipp.TagInteger, goipp.Integer(42))})

	id, err := New(false).Submit(context.Background(), printer.Destination{Server: server, Queue: "q"}, strings.NewReader("%PDF-1.7"), printer.Options{Copies: 1})
	if err != nil || id != "42" {
		t.Errorf("Submit = %q, %v; want 42", id, err)
	}
}
