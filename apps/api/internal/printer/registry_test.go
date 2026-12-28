package printer_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
)

const testServer = "http://pi:631"

// fakeProvider is a print server whose queues behave as their names say. Any
// type with the right methods satisfies Provider, so no mocking library is needed.
type fakeProvider struct {
	asked func(printer.Destination) // called on every Inspect, if set
}

func (f fakeProvider) Simulated() bool { return true }

func (f fakeProvider) Queues(ctx context.Context, server string) ([]printer.Queue, error) {
	switch server {
	case testServer:
		return []printer.Queue{{Name: "Online", Description: "Office", Model: "M"}, {Name: "free"}}, nil
	case "http://accents":
		return []printer.Queue{{Name: "ÁREA"}, {Name: "área"}}, nil
	case "http://empty":
		return nil, nil
	case "http://silent":
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return nil, errors.New("connection refused")
}

func (f fakeProvider) Inspect(ctx context.Context, d printer.Destination) (printer.QueueState, error) {
	if f.asked != nil {
		f.asked(d)
	}
	switch {
	case strings.HasPrefix(d.Queue, "silent"):
		<-ctx.Done()
		return printer.QueueState{}, ctx.Err()
	case d.Queue == "removed":
		return printer.QueueState{}, printing.ErrQueueNotFound
	case d.Queue == "broken":
		return printer.QueueState{}, errors.New("connection refused")
	}
	return printer.QueueState{Model: "M", Status: printer.Status(d.Queue), Capabilities: printer.Capabilities{MaxCopies: 5}}, nil
}

// newRegistry returns a registry on a new database, with the given server ("" for
// none) and one printer per queue, named after it.
func newRegistry(t *testing.T, provider printer.Provider, server string, queues ...string) *printer.Registry {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "printhub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if server != "" {
		if err := st.SetPrintServerURL(ctx, server, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	for _, queue := range queues {
		if err := st.CreatePrinter(ctx, printer.ID("id-"+queue), "Printer "+queue, queue, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	return printer.NewRegistry(st, provider)
}

func TestListReportsEveryStatus(t *testing.T) {
	reg := newRegistry(t, fakeProvider{}, testServer, "online", "offline", "removed", "broken", "")

	printers, err := reg.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]printer.Status{}
	for _, p := range printers {
		got[p.Destination.Queue] = p.Status
		answered := p.Status == printer.StatusOnline || p.Status == printer.StatusOffline
		if (p.Capabilities.MaxCopies == 5) != answered || (p.Model == "M") != answered || !p.Simulated {
			t.Errorf("%q = %+v", p.Destination.Queue, p)
		}
	}
	want := map[string]printer.Status{
		"online": "online", "offline": "offline", "removed": "queue_missing", "broken": "server_unreachable", "": "unlinked",
	}
	for queue, status := range want {
		if got[queue] != status {
			t.Errorf("queue %q: status = %s, want %s", queue, got[queue], status)
		}
	}
}

func TestPrintersWithoutADestinationAreNotAskedAbout(t *testing.T) {
	provider := fakeProvider{asked: func(d printer.Destination) { t.Errorf("asked about %+v", d) }}

	for _, server := range []string{"", testServer} {
		reg := newRegistry(t, provider, server, "")
		if p, err := reg.Get(context.Background(), "id-"); err != nil || p.Status != printer.StatusUnlinked {
			t.Errorf("server %q, no queue: %s, %v; want unlinked", server, p.Status, err)
		}
	}
	reg := newRegistry(t, provider, "", "online")
	if p, err := reg.Get(context.Background(), "id-online"); err != nil || p.Status != printer.StatusServerUnreachable {
		t.Errorf("no server: %s, %v; want server_unreachable", p.Status, err)
	}
}

// One silent printer, or many, cost the page 3 seconds in total.
func TestListWaitsThreeSecondsAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reg := newRegistry(t, fakeProvider{}, testServer, "silent-1", "silent-2", "silent-3", "online")
		start := time.Now()

		printers, err := reg.List(t.Context())

		if err != nil || len(printers) != 4 {
			t.Fatalf("List = %d printers, %v; want 4", len(printers), err)
		}
		if waited := time.Since(start); waited != 3*time.Second {
			t.Errorf("waited %v, want 3s", waited)
		}
		for _, p := range printers {
			want := printer.StatusServerUnreachable
			if p.Destination.Queue == "online" {
				want = printer.StatusOnline
			}
			if p.Status != want {
				t.Errorf("%s: %s, want %s", p.Name, p.Status, want)
			}
		}
	})
}

func TestListStopsWhenTheCallerLeaves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reg := newRegistry(t, fakeProvider{}, testServer, "silent")
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		if _, err := reg.List(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the caller's", err)
		}
	})
}

func TestQueues(t *testing.T) {
	ctx := context.Background()
	reg := newRegistry(t, fakeProvider{}, testServer, "online", "")

	saved, err := reg.Queues(ctx)
	if err != nil || len(saved) != 2 {
		t.Fatalf("Queues = %+v, %v; want 2", saved, err)
	}
	// CUPS ignores case: "Online" is the queue of the printer linked to "online".
	if q := saved[0]; q.Name != "Online" || q.Description != "Office" || q.LinkedTo == nil || q.LinkedTo.ID != "id-online" {
		t.Errorf("linked queue = %+v", q)
	}
	if q := saved[1]; q.Name != "free" || q.LinkedTo != nil {
		t.Errorf("free queue = %+v", q)
	}

	accents, err := newRegistry(t, fakeProvider{}, "http://accents", "Área", "área").Queues(ctx)
	if err != nil || len(accents) != 2 || accents[0].LinkedTo.ID != "id-Área" || accents[1].LinkedTo.ID != "id-área" {
		t.Errorf("queues that differ in an accented letter = %+v, %v; want each with its own printer", accents, err)
	}

	if queues, err := reg.TestServer(ctx, "http://empty"); err != nil || len(queues) != 0 {
		t.Errorf("server without queues: %v, %v; want none and no error", queues, err)
	}
	if _, err := reg.TestServer(ctx, "http://off"); !errors.Is(err, printer.ErrServerUnreachable) {
		t.Errorf("server off: err = %v, want ErrServerUnreachable", err)
	}
	if server, err := reg.Server(ctx); err != nil || server.URL != testServer {
		t.Errorf("server after the tests = %+v, %v; want it unchanged", server, err)
	}
	if _, err := newRegistry(t, fakeProvider{}, "").Queues(ctx); !errors.Is(err, printer.ErrServerUnreachable) {
		t.Errorf("no server: err = %v, want ErrServerUnreachable", err)
	}
}

func TestTestServerWaitsThreeSecondsAtMost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		reg := newRegistry(t, fakeProvider{}, "")
		start := time.Now()
		if _, err := reg.TestServer(t.Context(), "http://silent"); !errors.Is(err, printer.ErrServerUnreachable) {
			t.Errorf("err = %v, want ErrServerUnreachable", err)
		}
		if waited := time.Since(start); waited != 3*time.Second {
			t.Errorf("waited %v, want 3s", waited)
		}
	})
}

func TestServerAddress(t *testing.T) {
	ctx := context.Background()
	reg := newRegistry(t, fakeProvider{}, "")

	valid := map[string]string{
		"http://pi:631":           "http://pi:631",
		"http://pi:631/":          "http://pi:631",
		"HTTP://Pi.Local:631":     "http://pi.local:631",
		"https://pi":              "https://pi",
		"http://192.168.0.10:631": "http://192.168.0.10:631",
		"http://[fe80::1]:631":    "http://[fe80::1]:631",
		"http://pi:1":             "http://pi:1",
		"http://pi:65535":         "http://pi:65535",
	}
	for raw, want := range valid {
		if server, err := reg.SetServer(ctx, raw); err != nil || server.URL != want {
			t.Errorf("%q: %+v, %v; want %s", raw, server, err, want)
		}
	}

	invalid := []string{
		"pi", "pi:631", "192.168.0.10", "ipp://pi:631", "ftp://pi", "//pi", "http:pi", "http://", "http://:631", "http:///x",
		"http://pi:", "http://pi:0", "http://pi:65536", "http://pi:-1", "http://pi:x",
		"http://user@pi", "http://user:secret@pi", "http://pi/printers", "http://pi//", "http://pi?a=1", "http://pi?", "http://pi/?", "http://pi#a", "http://pi#",
		" http://pi", "http://pi ", "http://p i", "http://pi\n", "http://pi\x00", "http://pi\u00a0",
	}
	for _, raw := range append(invalid, "") {
		want := []printer.FieldError{{Field: "url", Reason: "invalid_format"}}
		if raw == "" {
			want[0].Reason = "required"
		}
		_, setErr := reg.SetServer(ctx, raw)
		_, testErr := reg.TestServer(ctx, raw)
		for _, err := range []error{setErr, testErr} {
			var invalid *printer.ValidationError
			if !errors.As(err, &invalid) || !slices.Equal(invalid.Fields, want) {
				t.Errorf("%q: err = %v, want %v", raw, err, want)
			}
		}
	}
}

func TestCreateAndUpdateValidate(t *testing.T) {
	ctx := context.Background()
	reg := newRegistry(t, fakeProvider{}, testServer, "online")
	name := func(reason string) printer.FieldError { return printer.FieldError{Field: "name", Reason: reason} }
	queue := printer.FieldError{Field: "queueName", Reason: "invalid_format"}

	for _, tt := range []struct {
		name, queue string
		want        []printer.FieldError
	}{
		{name: "", want: []printer.FieldError{name("required")}},
		{name: " \t\n", want: []printer.FieldError{name("required")}},
		{name: strings.Repeat("é", 101), want: []printer.FieldError{name("too_long")}},
		{name: "a\nb", want: []printer.FieldError{name("invalid_format")}},
		{name: "ok", queue: " ", want: []printer.FieldError{queue}},
		{name: "ok", queue: "a b", want: []printer.FieldError{queue}},
		{name: "ok", queue: "a/b", want: []printer.FieldError{queue}},
		{name: "ok", queue: "a#b", want: []printer.FieldError{queue}},
		{name: "ok", queue: "a\x7f", want: []printer.FieldError{queue}},
		{name: "ok", queue: strings.Repeat("q", 128), want: []printer.FieldError{queue}},
		{name: "", queue: "a/b", want: []printer.FieldError{name("required"), queue}},
	} {
		_, createErr := reg.Create(ctx, tt.name, tt.queue)
		_, updateErr := reg.Update(ctx, "id-online", tt.name, tt.queue)
		for _, err := range []error{createErr, updateErr} {
			var invalid *printer.ValidationError
			if !errors.As(err, &invalid) || !slices.Equal(invalid.Fields, tt.want) {
				t.Errorf("name %q, queue %q: err = %v, want %v", tt.name, tt.queue, err, tt.want)
			}
		}
	}

	longest, queueName := strings.Repeat("é", 100), strings.Repeat("q", 127)
	p, err := reg.Create(ctx, "  "+longest+"  ", queueName)
	if err != nil || p.Name != longest || p.Destination != (printer.Destination{Server: testServer, Queue: queueName}) {
		t.Errorf("longest name and queue: %+v, %v", p, err)
	}
	other, err := reg.Create(ctx, longest, "") // names may repeat
	if err != nil || other.ID == p.ID || other.ID == "" || other.Status != printer.StatusUnlinked {
		t.Errorf("same name, no queue: %+v, %v", other, err)
	}
}
