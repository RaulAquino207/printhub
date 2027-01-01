package worker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"math/rand/v2"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing"
	"github.com/RaulAquino207/printhub/apps/api/internal/printing/mock"
)

// lateProvider runs a function after the real provider did its work and before
// the worker gets the answer. An error from it replaces the answer.
type lateProvider struct {
	Provider
	submit, status, cancel func() error
}

func call(f func() error) error {
	if f == nil {
		return nil
	}
	return f()
}

func (p lateProvider) Submit(ctx context.Context, to printer.Destination, doc io.Reader, opts printer.Options) (string, error) {
	id, err := p.Provider.Submit(ctx, to, doc, opts)
	if late := call(p.submit); late != nil {
		return "", late
	}
	return id, err
}

func (p lateProvider) JobStatus(ctx context.Context, server, id string) (printing.JobStatus, error) {
	st, err := p.Provider.JobStatus(ctx, server, id)
	if late := call(p.status); late != nil {
		return printing.JobStatus{}, late
	}
	return st, err
}

func (p lateProvider) Cancel(ctx context.Context, server, id string) error {
	err := p.Provider.Cancel(ctx, server, id)
	if late := call(p.cancel); late != nil {
		return late
	}
	return err
}

func TestSubmitTimeoutFailsTheJobOnce(t *testing.T) {
	e := newEnv(t)
	sent := 0
	e.w.cfg.Provider = lateProvider{Provider: e.mock, submit: func() error {
		sent++
		return printing.ErrSubmitTimeout
	}}
	e.queue(t, "j1", "ok")

	e.w.pass(t.Context())
	e.w.pass(t.Context())

	if j := e.job(t, "j1"); j.Status != job.StatusFailed || j.FailureReason != ReasonSubmitTimeout {
		t.Errorf("job = %s %q, want failed submit_timeout", j.Status, j.FailureReason)
	}
	if sent != 1 || e.hasDocument(t, "j1") {
		t.Errorf("sent %d times, document kept: %v; want once and removed", sent, e.hasDocument(t, "j1"))
	}
}

func TestShutdownDuringSubmit(t *testing.T) {
	t.Run("no answer yet: the next start fails the job", func(t *testing.T) {
		e := newEnv(t)
		ctx, stop := context.WithCancel(t.Context())
		sent := 0
		e.w.cfg.Provider = lateProvider{Provider: e.mock, submit: func() error {
			sent++
			stop()
			return ctx.Err()
		}}
		e.queue(t, "j1", "ok")

		e.w.pass(ctx)
		if got := e.job(t, "j1").Status; got != job.StatusProcessing {
			t.Fatalf("status after the shutdown = %s, want processing", got)
		}
		e.w.pass(t.Context())
		if j := e.job(t, "j1"); j.Status != job.StatusFailed || j.FailureReason != ReasonInterrupted || sent != 1 {
			t.Errorf("job = %s %q, sent %d times; want failed interrupted, sent once", j.Status, j.FailureReason, sent)
		}
	})

	t.Run("accepted: the job keeps its provider ID", func(t *testing.T) {
		e := newEnv(t)
		ctx, stop := context.WithCancel(t.Context())
		e.w.cfg.Provider = lateProvider{Provider: e.mock, submit: func() error { stop(); return nil }}
		e.queue(t, "j1", "ok")

		e.w.pass(ctx)
		if j := e.job(t, "j1"); j.Status != job.StatusSubmitted || j.ProviderJobID == "" {
			t.Errorf("job = %s (provider id %q), want submitted with an ID", j.Status, j.ProviderJobID)
		}
	})
}

// A job cancelled while the provider reports its status stays cancelled,
// whatever the late report says.
func TestCancelDuringPoll(t *testing.T) {
	for name, late := range map[string]error{"printing": nil, "unknown job": printing.ErrUnknownJob} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.queue(t, "j1", "ok")
			e.w.pass(t.Context())
			e.clock.advance(time.Second) // printing at the provider
			e.w.cfg.Provider = lateProvider{Provider: e.mock, status: func() error {
				if _, err := e.w.Cancel(t.Context(), "j1"); err != nil {
					t.Errorf("Cancel: %v", err)
				}
				return late
			}}

			e.w.pass(t.Context())

			want := []job.Status{job.StatusQueued, job.StatusProcessing, job.StatusSubmitted, job.StatusCancelled}
			if j := e.job(t, "j1"); j.Status != job.StatusCancelled || !slices.Equal(statuses(j), want) {
				t.Errorf("job = %s after %v, want cancelled after %v", j.Status, statuses(j), want)
			}
		})
	}
}

// While the provider cancels a job, only Cancel changes it: whatever the worker
// sees or already asked, the job stays unfinished, so nobody can change its
// server or its printer.
func TestPollDuringCancel(t *testing.T) {
	submitted := []job.Status{job.StatusQueued, job.StatusProcessing, job.StatusSubmitted}
	noAnswer := errors.New("no answer")
	for name, tt := range map[string]struct {
		printed time.Duration // since the submission
		late    error         // replaces the provider's answer to Cancel
		want    error
		last    job.Status // after the next pass
	}{
		"cancelled":        {0, nil, nil, job.StatusCancelled},
		"unknown job":      {0, printing.ErrUnknownJob, nil, job.StatusCancelled},
		"already finished": {time.Minute, nil, ErrNotCancellable, job.StatusCompleted},
		"no answer":        {0, noAnswer, noAnswer, job.StatusCancelled},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.queue(t, "j1", "ok")
			e.w.pass(t.Context())
			e.clock.advance(tt.printed)

			cancelling, release, cancelled := make(chan struct{}), make(chan struct{}), make(chan error)
			polls := 0
			e.w.cfg.Provider = lateProvider{
				Provider: e.mock,
				status: func() error {
					if polls++; polls > 1 {
						return nil
					}
					go func() {
						_, err := e.w.Cancel(t.Context(), "j1")
						cancelled <- err
					}()
					<-cancelling
					return printing.ErrUnknownJob // the provider forgot the cancelled job
				},
				cancel: func() error {
					close(cancelling)
					<-release
					return tt.late
				},
			}

			e.w.pass(t.Context()) // asked before Cancel, answered during it
			e.w.pass(t.Context()) // starts during it
			if got := statuses(e.job(t, "j1")); !slices.Equal(got, submitted) || polls != 1 {
				t.Errorf("during Cancel: history %v after %d polls, want %v after 1", got, polls, submitted)
			}
			for change, err := range e.changePrinter(t, "ok") {
				if !errors.Is(err, printer.ErrActiveJobs) {
					t.Errorf("%s during Cancel: err = %v, want ErrActiveJobs", change, err)
				}
			}
			close(release)
			if err := <-cancelled; !errors.Is(err, tt.want) {
				t.Errorf("Cancel: err = %v, want %v", err, tt.want)
			}

			e.w.pass(t.Context())
			if got := statuses(e.job(t, "j1")); !slices.Equal(got, append(submitted[:3:3], tt.last)) {
				t.Errorf("history = %v, want %v and then %s", got, submitted, tt.last)
			}
			for change, err := range e.changePrinter(t, "ok") {
				if err != nil {
					t.Errorf("%s afterwards: %v", change, err)
				}
			}
		})
	}
}

// changePrinter tries everything that an unfinished job of the printer forbids.
func (e *env) changePrinter(t *testing.T, id printer.ID) iter.Seq2[string, error] {
	ctx := t.Context()
	return func(yield func(string, error) bool) {
		_ = yield("change the server", e.store.SetPrintServerURL(ctx, "http://other", e.clock.now())) &&
			yield("link another queue", e.store.UpdatePrinter(ctx, id, string(id), "q-other", e.clock.now())) &&
			yield("delete the printer", e.store.DeletePrinter(ctx, id))
	}
}

// A Cancel is refused at once while another one of the same job waits for the
// provider, however that one ends. A later Cancel follows the usual rules.
func TestCancelTwice(t *testing.T) {
	noAnswer := errors.New("no answer")
	for name, tt := range map[string]struct {
		answer error // of the provider to the first Cancel
		first  error
		later  error
		calls  int // after the later Cancel
	}{
		"cancelled":        {nil, nil, ErrNotCancellable, 1},
		"unknown job":      {printing.ErrUnknownJob, nil, ErrNotCancellable, 1},
		"already finished": {printing.ErrJobFinished, ErrNotCancellable, ErrNotCancellable, 2},
		"no answer":        {noAnswer, noAnswer, noAnswer, 2},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.queue(t, "j1", "ok")
			e.w.pass(t.Context())
			calls := 0
			e.w.cfg.Provider = lateProvider{Provider: e.mock, cancel: func() error {
				if calls++; calls > 1 {
					return tt.answer
				}
				if _, err := e.w.Cancel(t.Context(), "j1"); !errors.Is(err, ErrNotCancellable) || calls != 1 {
					t.Errorf("second Cancel: err = %v after %d provider calls, want ErrNotCancellable after 1", err, calls)
				}
				return tt.answer
			}}

			if _, err := e.w.Cancel(t.Context(), "j1"); !errors.Is(err, tt.first) {
				t.Errorf("first Cancel: err = %v, want %v", err, tt.first)
			}
			if _, err := e.w.Cancel(t.Context(), "j1"); !errors.Is(err, tt.later) || calls != tt.calls {
				t.Errorf("later Cancel: err = %v after %d provider calls, want %v after %d", err, calls, tt.later, tt.calls)
			}
		})
	}
}

// The provider may have cancelled the job of a caller that went away.
func TestCancelWhenTheCallerLeaves(t *testing.T) {
	e := newEnv(t)
	e.queue(t, "j1", "ok")
	e.w.pass(t.Context())
	ctx, leave := context.WithCancel(t.Context())
	e.w.cfg.Provider = lateProvider{Provider: e.mock, cancel: func() error { leave(); return nil }}

	if _, err := e.w.Cancel(ctx, "j1"); err != nil || e.job(t, "j1").Status != job.StatusCancelled {
		t.Errorf("Cancel: err = %v, job %s; want cancelled", err, e.job(t, "j1").Status)
	}
}

// A pass works on the jobs that it listed at the start. One that finished since
// then is not looked up on the server that replaced its own.
func TestPassSkipsJobsFinishedMeanwhile(t *testing.T) {
	e := newEnv(t)
	e.queue(t, "j1", "ok")
	e.queue(t, "j2", "ok")
	e.w.pass(t.Context())
	polls := 0
	e.w.cfg.Provider = lateProvider{Provider: e.mock, status: func() error {
		polls++
		for _, id := range []job.ID{"j1", "j2"} {
			if _, err := e.w.Cancel(t.Context(), id); err != nil {
				t.Errorf("Cancel %s: %v", id, err)
			}
		}
		if err := e.store.SetPrintServerURL(t.Context(), "http://other", e.clock.now()); err != nil {
			t.Errorf("change the server: %v", err)
		}
		return nil
	}}

	e.w.pass(t.Context())
	if polls != 1 {
		t.Errorf("asked about %d jobs, want only the first", polls)
	}
}

// Generated cases: whatever the order of answers, cancellations and failures,
// every job follows the lifecycle, a finished job never changes, nothing is
// sent twice, and the server and the printer of an unfinished job stay the same.
func TestRandomInterleavings(t *testing.T) {
	const cases, jobs = 40, 6
	for seed := range uint64(cases) {
		synctest.Test(t, func(t *testing.T) {
			e := newEnv(t)
			e.w.cfg.Now = time.Now
			e.mock.SetClock(time.Now)
			e.mock.SetTiming(mock.Timing{Queue: 10 * time.Second, Print: 20 * time.Second})
			e.w.cfg.Interval = time.Second

			var mu sync.Mutex // guards rnd
			rnd := rand.New(rand.NewPCG(seed, 0))
			random := func(n int) int { mu.Lock(); defer mu.Unlock(); return rnd.IntN(n) }
			pause := func(most time.Duration) { time.Sleep(time.Duration(random(int(most)))) }
			answer := func(failure error) func() error {
				return func() error {
					pause(4 * time.Second)
					if random(8) == 0 {
						return failure
					}
					return nil
				}
			}
			sent := 0
			late := answer(printing.ErrSubmitTimeout)
			e.w.cfg.Provider = lateProvider{
				Provider: e.mock,
				submit:   func() error { sent++; return late() },
				status:   answer(errors.New("no answer")),
				cancel:   answer(errors.New("no answer")),
			}

			ids := make([]job.ID, jobs)
			for i := range ids {
				ids[i] = job.ID(fmt.Sprintf("j%d", i))
				e.queue(t, ids[i], []printer.ID{"ok", "ok", "jam"}[random(3)])
			}

			ctx, stop := context.WithCancel(t.Context())
			var worker, users sync.WaitGroup
			worker.Go(func() { e.w.Run(ctx) })
			for _, id := range ids {
				for range 2 {
					users.Go(func() {
						pause(time.Minute) // about as long as the worker needs for all the jobs
						_, err := e.w.Cancel(t.Context(), id)
						if after := e.job(t, id); err == nil && after.Status != job.StatusCancelled {
							t.Errorf("seed %d: %s is %s after a successful Cancel", seed, id, after.Status)
						}
					})
				}
			}
			users.Go(func() {
				for range 10 {
					pause(10 * time.Second)
					for change, err := range e.changePrinter(t, "ok") {
						// Jobs only finish, so one that is unfinished afterwards was too.
						inUse := slices.ContainsFunc(e.unfinished(t), func(j *job.Job) bool { return j.Printer.ID == "ok" })
						if inUse && !errors.Is(err, printer.ErrActiveJobs) {
							t.Errorf("seed %d: %s with an unfinished job: err = %v", seed, change, err)
						}
					}
				}
			})
			users.Wait()
			for tries := 0; len(e.unfinished(t)) > 0 && tries < 100; tries++ {
				time.Sleep(time.Second)
			}
			stop()
			worker.Wait()

			submitted := 0
			for _, id := range ids {
				j := e.job(t, id)
				history := statuses(j)
				for i := 1; i < len(history); i++ {
					if !job.CanTransition(history[i-1], history[i]) {
						t.Errorf("seed %d: %s went through %v", seed, id, history)
					}
				}
				if !j.Status.Terminal() || history[len(history)-1] != j.Status || e.hasDocument(t, id) {
					t.Errorf("seed %d: %s ended as %s after %v, document kept: %v", seed, id, j.Status, history, e.hasDocument(t, id))
				}
				if slices.Contains(history, job.StatusProcessing) {
					submitted++
				}
			}
			if sent != submitted {
				t.Errorf("seed %d: %d submissions for %d jobs", seed, sent, submitted)
			}
		})
	}
}

func (e *env) unfinished(t *testing.T) []*job.Job {
	t.Helper()
	jobs, err := e.store.ListUnfinished(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return jobs
}
