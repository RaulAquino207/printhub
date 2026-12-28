//go:build integration

// Integration tests against a real CUPS server. They run only with the
// "integration" build tag and the development CUPS container:
//
//	moon run api:cups-up
//	moon run api:test-integration
//
// The container's queues print to /dev/null: passing tests prove the IPP
// integration, not that anything can be printed on paper.
package cups

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
)

const testPDF = "%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj 2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj 3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"

// startIntegration returns a provider and the address of the CUPS container.
func startIntegration(t *testing.T) (*Provider, string) {
	t.Helper()
	server := os.Getenv("PRINTHUB_TEST_CUPS_URL")
	if server == "" {
		server = "http://localhost:6631"
	}
	p := New(true)
	if _, err := p.Queues(context.Background(), server); err != nil {
		t.Fatalf("CUPS not reachable at %s (start it with: moon run api:cups-up): %v", server, err)
	}
	return p, server
}

var mono = printer.Options{Copies: 1, ColorMode: printer.ColorModeMonochrome, PaperSize: "A4", Orientation: printer.OrientationPortrait}

func waitForState(t *testing.T, p *Provider, server, id string, want printing.JobState) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		st, err := p.JobStatus(context.Background(), server, id)
		if err != nil {
			t.Fatalf("JobStatus(%s): %v", id, err)
		}
		if st.State == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %s is %s, want %s", id, st.State, want)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestDiscoveryAndCapabilities(t *testing.T) {
	p, server := startIntegration(t)
	ctx := context.Background()

	found, err := p.Queues(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	var queues []string
	for _, q := range found {
		queues = append(queues, q.Name)
	}
	for _, q := range []string{"virtual-mono", "virtual-color", "virtual-paused"} {
		if !slices.Contains(queues, q) {
			t.Errorf("queue %s not discovered (got %v)", q, queues)
		}
	}

	tests := []struct {
		queue      string
		status     printer.Status
		colorModes []printer.ColorMode
		duplex     bool
	}{
		{"virtual-mono", printer.StatusOnline, []printer.ColorMode{printer.ColorModeMonochrome}, false},
		{"virtual-color", printer.StatusOnline, []printer.ColorMode{printer.ColorModeColor, printer.ColorModeMonochrome}, true},
		{"virtual-paused", printer.StatusOffline, []printer.ColorMode{printer.ColorModeMonochrome}, false},
	}
	for _, tt := range tests {
		t.Run(tt.queue, func(t *testing.T) {
			state, err := p.Inspect(ctx, printer.Destination{Server: server, Queue: tt.queue})
			if err != nil {
				t.Fatal(err)
			}
			if state.Status != tt.status {
				t.Errorf("status = %s, want %s", state.Status, tt.status)
			}
			c := state.Capabilities
			if !slices.Equal(c.ColorModes, tt.colorModes) || c.Duplex != tt.duplex {
				t.Errorf("capabilities = %+v", c)
			}
			if !slices.Contains(c.PaperSizes, "A4") || !slices.Contains(c.PaperSizes, "Letter") {
				t.Errorf("paper sizes = %v, want A4 and Letter", c.PaperSizes)
			}
			if c.MaxCopies < 1 || len(c.Orientations) == 0 {
				t.Errorf("capabilities = %+v", c)
			}
		})
	}
}

func TestPrintJobCompletes(t *testing.T) {
	p, server := startIntegration(t)
	opts := mono
	opts.Copies = 2
	opts.PageRanges = "1"

	id, err := p.Submit(context.Background(), printer.Destination{Server: server, Queue: "virtual-mono"}, strings.NewReader(testPDF), opts)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitForState(t, p, server, id, printing.JobCompleted)
}

func TestCancelPendingJob(t *testing.T) {
	p, server := startIntegration(t)
	ctx := context.Background()

	// The paused queue keeps jobs pending forever.
	id, err := p.Submit(ctx, printer.Destination{Server: server, Queue: "virtual-paused"}, strings.NewReader(testPDF), mono)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	waitForState(t, p, server, id, printing.JobPending)

	if err := p.Cancel(ctx, server, id); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	waitForState(t, p, server, id, printing.JobCancelled)

	if err := p.Cancel(ctx, server, id); !errors.Is(err, printing.ErrJobFinished) {
		t.Errorf("second Cancel err = %v, want ErrJobFinished", err)
	}
}

func TestErrors(t *testing.T) {
	p, server := startIntegration(t)
	ctx := context.Background()

	if _, err := p.Submit(ctx, printer.Destination{Server: server, Queue: "no-such-queue"}, strings.NewReader(testPDF), mono); !errors.Is(err, printing.ErrPrinterUnavailable) {
		t.Errorf("Submit to missing queue err = %v, want ErrPrinterUnavailable", err)
	}
	if _, err := p.Inspect(ctx, printer.Destination{Server: server, Queue: "no-such-queue"}); !errors.Is(err, printing.ErrQueueNotFound) {
		t.Errorf("Inspect missing queue err = %v, want ErrQueueNotFound", err)
	}
	if _, err := p.JobStatus(ctx, server, "999999"); !errors.Is(err, printing.ErrUnknownJob) {
		t.Errorf("JobStatus of unknown job err = %v, want ErrUnknownJob", err)
	}
	if err := p.Cancel(ctx, server, "999999"); !errors.Is(err, printing.ErrUnknownJob) {
		t.Errorf("Cancel of unknown job err = %v, want ErrUnknownJob", err)
	}
}
