package cups

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/OpenPrinting/goipp"

	"github.com/RaulAquino207/printhub/apps/api/internal/document"
	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
	"github.com/RaulAquino207/printhub/apps/api/internal/worker"
)

// These tests run in a synctest bubble with a server in memory: they wait for
// the real deadlines, but on a fake clock.

// connect returns a provider that reaches the handler at any address.
func connect(t *testing.T, handler http.HandlerFunc) *Provider {
	t.Helper()
	srv := httptest.NewTestServer(t, handler)
	// The connection in memory takes any amount of data. A real one makes the
	// client wait for a slow server.
	srv.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		c.(interface{ SetReadBufferSize(int) }).SetReadBufferSize(64 << 10)
		return ctx
	}
	p := New(true)
	p.http = srv.Client()
	return p
}

// hang never answers. It returns when the test ends, so the server can close.
func hang(t *testing.T) { <-t.Context().Done() }

func readAll(t *testing.T, r *http.Request) *goipp.Message {
	t.Helper()
	var req goipp.Message
	if err := req.Decode(r.Body); err != nil {
		t.Errorf("decode request: %v", err)
	}
	io.Copy(io.Discard, r.Body)
	return &req
}

func answer(w io.Writer, req *goipp.Message, printerAttrs, jobAttrs goipp.Attributes) {
	resp := goipp.NewResponse(goipp.DefaultVersion, goipp.StatusOk, req.RequestID)
	resp.Printer, resp.Job = printerAttrs, jobAttrs
	resp.Encode(w)
}

var jobID42 = goipp.Attributes{goipp.MakeAttr("job-id", goipp.TagInteger, goipp.Integer(42))}

// zeros is a document without an end.
type zeros struct{}

func (zeros) Read(b []byte) (int, error) { return len(b), nil }

func TestSubmitDeadlines(t *testing.T) {
	small := func() io.Reader { return strings.NewReader("%PDF-1.7") }
	big := func() io.Reader { return io.LimitReader(zeros{}, 12<<20) }
	endless := func() io.Reader { return zeros{} }
	neverReads := func(t *testing.T, _ http.ResponseWriter, _ *http.Request) { hang(t) }
	// Takes 1 MB every 10 seconds, so more than 2 minutes for the big document.
	slow := func(_ *testing.T, w http.ResponseWriter, r *http.Request) {
		var req goipp.Message
		req.Decode(r.Body)
		for {
			time.Sleep(10 * time.Second)
			if _, err := io.CopyN(io.Discard, r.Body, 1<<20); err != nil {
				break
			}
		}
		answer(w, &req, nil, jobID42)
	}

	// Sends the headers, then n halves of the answer, one part every 20 seconds.
	answersHalves := func(n int) func(*testing.T, http.ResponseWriter, *http.Request) {
		return func(t *testing.T, w http.ResponseWriter, r *http.Request) {
			var body bytes.Buffer
			answer(&body, readAll(t, r), nil, jobID42)
			half := body.Len()/2 + 1
			time.Sleep(20 * time.Second)
			w.(http.Flusher).Flush()
			for range n {
				time.Sleep(20 * time.Second)
				w.Write(body.Next(half))
				w.(http.Flusher).Flush()
			}
			if body.Len() > 0 {
				hang(t)
			}
		}
	}

	for _, tt := range []struct {
		name    string
		doc     func() io.Reader
		server  func(*testing.T, http.ResponseWriter, *http.Request)
		want    error
		elapsed time.Duration
	}{
		{"server never reads a small document", small, neverReads, printing.ErrSubmitTimeout, submitIdle},
		{"server never reads a big document", big, neverReads, printing.ErrSubmitTimeout, submitIdle},
		{"server reads everything and never answers", big, func(t *testing.T, _ http.ResponseWriter, r *http.Request) {
			readAll(t, r)
			hang(t)
		}, printing.ErrSubmitTimeout, submitIdle},
		{"server stops in the middle of the answer", small, func(t *testing.T, w http.ResponseWriter, r *http.Request) {
			readAll(t, r)
			w.Write([]byte{2, 0, 0, 0})
			w.(http.Flusher).Flush()
			hang(t)
		}, printing.ErrSubmitTimeout, submitIdle},
		{"server stops after a slow half of the answer", small, answersHalves(1), printing.ErrSubmitTimeout, 40*time.Second + submitIdle},
		{"slow answer that arrives", small, answersHalves(2), nil, 60 * time.Second},
		{"document moves but never ends", endless, slow, printing.ErrSubmitTimeout, submitMax},
		{"slow server that works", big, slow, nil, 130 * time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := connect(t, func(w http.ResponseWriter, r *http.Request) { tt.server(t, w, r) })
				start := time.Now()

				id, err := p.Submit(t.Context(), printer.Destination{Server: "http://pi", Queue: "q"}, tt.doc(), printer.Options{})

				if !errors.Is(err, tt.want) || (tt.want == nil) != (id == "42") {
					t.Errorf("Submit = %q, %v; want error %v", id, err, tt.want)
				}
				if got := time.Since(start); got != tt.elapsed {
					t.Errorf("took %v, want %v", got, tt.elapsed)
				}
			})
		})
	}
}

func TestSubmitWithoutAConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := New(true)
		p.http = &http.Client{Transport: &http.Transport{
			DialContext: func(context.Context, string, string) (net.Conn, error) {
				hang(t)
				return nil, errors.New("test ended")
			},
		}}
		start := time.Now()

		_, err := p.Submit(t.Context(), printer.Destination{Server: "http://pi", Queue: "q"}, strings.NewReader("%PDF-1.7"), printer.Options{})
		if got := time.Since(start); !errors.Is(err, printing.ErrSubmitTimeout) || got != submitIdle {
			t.Errorf("err = %v after %v, want ErrSubmitTimeout after %v", err, got, submitIdle)
		}
	})
}

// A caller that gives up is not a server that stopped answering.
func TestSubmitCancelledByTheCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := connect(t, func(http.ResponseWriter, *http.Request) { hang(t) })
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		_, err := p.Submit(ctx, printer.Destination{Server: "http://pi", Queue: "q"}, strings.NewReader("%PDF-1.7"), printer.Options{})
		if err == nil || errors.Is(err, printing.ErrSubmitTimeout) {
			t.Errorf("err = %v, want an error that is not ErrSubmitTimeout", err)
		}
	})
}

// The whole path with a CUPS that takes a document and stops answering: the
// submission ends as a failure, it is not repeated, other jobs go on, and
// cancelling answers at once.
func TestStalledCUPSDoesNotStopTheWorker(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx := t.Context()
		var submissions atomic.Int32
		provider := connect(t, func(w http.ResponseWriter, r *http.Request) {
			req := readAll(t, r)
			switch goipp.Op(req.Code) {
			case goipp.OpGetPrinterAttributes:
				answer(w, req, goipp.Attributes{
					goipp.MakeAttr("printer-state", goipp.TagEnum, goipp.Integer(3)),
					goipp.MakeAttr("printer-is-accepting-jobs", goipp.TagBoolean, goipp.Boolean(true)),
				}, nil)
			case goipp.OpPrintJob:
				if r.URL.Path == queuePath("stalled") {
					submissions.Add(1)
					hang(t)
					return
				}
				answer(w, req, nil, jobID42)
			case goipp.OpGetJobAttributes:
				answer(w, req, nil, goipp.Attributes{goipp.MakeAttr("job-state", goipp.TagEnum, goipp.Integer(jobCompleted))})
			}
		})

		dir := t.TempDir()
		db, err := store.Open(ctx, filepath.Join(dir, "printhub.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		docs, err := document.NewStorage(filepath.Join(dir, "documents"), 1<<20)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SetPrintServerURL(ctx, "http://pi", time.Now()); err != nil {
			t.Fatal(err)
		}
		w := worker.New(worker.Config{
			Store: db, Printers: printer.NewRegistry(db, provider), Provider: provider, Documents: docs,
			Logger: slog.New(slog.DiscardHandler), Interval: time.Second,
		})
		queue := func(id job.ID, on string) {
			t.Helper()
			if _, err := docs.Save(string(id), strings.NewReader("%PDF-1.7")); err != nil {
				t.Fatal(err)
			}
			j := job.New(id, job.PrinterSnapshot{ID: printer.ID(on)}, job.Document{Name: "a.pdf"}, printer.Options{Copies: 1}, time.Now())
			if err := db.SaveJob(ctx, j); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond) // the worker takes the oldest first
		}
		for _, name := range []string{"stalled", "works"} {
			if err := db.CreatePrinter(ctx, printer.ID(name), name, name, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		queue("a", "stalled")
		queue("b", "works")
		queue("c", "works")

		runCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() { w.Run(runCtx); close(done) }()
		defer func() { stop(); <-done }()

		// "a" is being sent.
		time.Sleep(time.Second)
		start := time.Now()
		if _, err := w.Cancel(ctx, "a"); !errors.Is(err, worker.ErrNotCancellable) {
			t.Errorf("cancel the job being sent: err = %v, want ErrNotCancellable", err)
		}
		if j, err := w.Cancel(ctx, "c"); err != nil || j.Status != job.StatusCancelled {
			t.Errorf("cancel a queued job = %v, %v; want cancelled", j, err)
		}
		changes := map[string]func() error{
			"change the server":  func() error { return db.SetPrintServerURL(ctx, "http://other", time.Now()) },
			"link another queue": func() error { return db.UpdatePrinter(ctx, "stalled", "stalled", "other", time.Now()) },
			"delete the printer": func() error { return db.DeletePrinter(ctx, "stalled") },
		}
		for change, try := range changes {
			if err := try(); !errors.Is(err, printer.ErrActiveJobs) {
				t.Errorf("%s during the submission: err = %v, want ErrActiveJobs", change, err)
			}
		}
		if waited := time.Since(start); waited != 0 {
			t.Errorf("waited %v for the stalled server", waited)
		}

		time.Sleep(submitIdle + 5*time.Second)
		for id, want := range map[job.ID]struct {
			status job.Status
			reason string
		}{
			"a": {job.StatusFailed, worker.ReasonSubmitTimeout},
			"b": {job.StatusCompleted, ""},
			"c": {job.StatusCancelled, ""},
		} {
			if j, err := db.GetJob(ctx, id); err != nil || j.Status != want.status || j.FailureReason != want.reason {
				t.Errorf("job %s = %+v, %v; want %s %q", id, j, err, want.status, want.reason)
			}
		}
		if got := submissions.Load(); got != 1 {
			t.Errorf("the stalled job was sent %d times, want 1", got)
		}
		if left, err := docs.IDs(); err != nil || len(left) != 0 {
			t.Errorf("documents left: %v, %v", left, err)
		}
		for _, change := range []string{"change the server", "link another queue", "delete the printer"} {
			if err := changes[change](); err != nil {
				t.Errorf("%s afterwards: %v", change, err)
			}
		}
	})
}
