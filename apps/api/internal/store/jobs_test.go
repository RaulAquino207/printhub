package store

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

func mustSub(t *testing.T) fs.FS {
	t.Helper()
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func openTestStore(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(context.Background(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return s
}

// t0 is in UTC without a monotonic reading, like the times read back from
// the database, so reflect.DeepEqual can compare whole jobs.
var t0 = time.Date(2026, 10, 25, 12, 0, 0, 123456789, time.UTC)

func at(sec int) time.Time { return t0.Add(time.Duration(sec) * time.Second) }

func newJob(id job.ID, created time.Time) *job.Job {
	j := job.New(id,
		job.PrinterSnapshot{ID: "color-laser", Name: "Laser colorida", Model: "Simulated color laser", Simulated: true},
		job.Document{Name: "relatório.pdf", SizeBytes: 48213},
		printer.Options{
			Copies:      2,
			ColorMode:   printer.ColorModeColor,
			PaperSize:   "A4",
			Orientation: printer.OrientationLandscape,
			Duplex:      true,
			PageRanges:  "1-3, 5",
		},
		created,
	)
	j.CreatedBy = "maria"
	return j
}

func TestOpenConfiguresSQLite(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()

	pragmas := map[string]string{
		"journal_mode": "wal",
		"busy_timeout": "5000",
		"foreign_keys": "1",
		"synchronous":  "1", // NORMAL
	}
	for name, want := range pragmas {
		var got string
		if err := s.db.QueryRow("PRAGMA " + name).Scan(&got); err != nil {
			t.Fatalf("PRAGMA %s: %v", name, err)
		}
		if got != want {
			t.Errorf("PRAGMA %s = %q, want %q", name, got, want)
		}
	}
}

// TestJobSurvivesReopen is the real persistence check: write, close the
// database, open the same file again, read back.
func TestJobSurvivesReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "printhub.db")

	want := newJob("job-1", t0)
	steps := []func() error{
		func() error { return want.StartProcessing(at(1)) },
		func() error { return want.MarkSubmitted("cups-42", at(2)) },
		func() error { return want.Fail("printer went offline", at(3)) },
	}

	s := openTestStore(t, path)
	if err := s.SaveJob(ctx, want); err != nil {
		t.Fatalf("SaveJob (created): %v", err)
	}
	// Save after every transition, as the worker will.
	for _, step := range steps {
		if err := step(); err != nil {
			t.Fatal(err)
		}
		if err := s.SaveJob(ctx, want); err != nil {
			t.Fatalf("SaveJob: %v", err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened := openTestStore(t, path)
	defer reopened.Close()

	got, err := reopened.GetJob(ctx, "job-1")
	if err != nil {
		t.Fatalf("GetJob after reopen: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("job after reopen:\n got  %+v\n want %+v", got, want)
	}
}

func TestSaveJobKeepsImmutableFields(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()

	j := newJob("job-1", t0)
	if err := s.SaveJob(ctx, j); err != nil {
		t.Fatal(err)
	}

	// Even if the in-memory snapshot were changed, the stored one must not be.
	j.Printer.Name = "Renamed"
	if err := j.StartProcessing(at(1)); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveJob(ctx, j); err != nil {
		t.Fatal(err)
	}

	got, err := s.GetJob(ctx, "job-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Printer.Name != "Laser colorida" {
		t.Errorf("printer name = %q, want the original snapshot", got.Printer.Name)
	}
	if got.Status != job.StatusProcessing || len(got.History) != 2 {
		t.Errorf("status %s with %d transitions, want processing with 2", got.Status, len(got.History))
	}
}

func TestGetJobNotFound(t *testing.T) {
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()

	if _, err := s.GetJob(context.Background(), "missing"); !errors.Is(err, job.ErrNotFound) {
		t.Errorf("err = %v, want job.ErrNotFound", err)
	}
}

func TestListUnfinished(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()

	// One job per status, created a second apart.
	jobs := map[job.ID]func(*job.Job, time.Time) error{
		"queued":     func(*job.Job, time.Time) error { return nil },
		"processing": func(j *job.Job, t time.Time) error { return j.StartProcessing(t) },
		"submitted": func(j *job.Job, t time.Time) error {
			return errors.Join(j.StartProcessing(t), j.MarkSubmitted("cups-1", t))
		},
		"completed": func(j *job.Job, t time.Time) error {
			return errors.Join(j.StartProcessing(t), j.MarkSubmitted("cups-2", t), j.Complete(t))
		},
		"cancelled": func(j *job.Job, t time.Time) error { return j.Cancel(t) },
	}
	order := []job.ID{"submitted", "queued", "completed", "processing", "cancelled"}
	for i, id := range order {
		j := newJob(id, at(i))
		if err := jobs[id](j, at(i)); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if err := s.SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	unfinished, err := s.ListUnfinished(ctx)
	if err != nil {
		t.Fatalf("ListUnfinished: %v", err)
	}

	var ids []job.ID
	for _, j := range unfinished {
		ids = append(ids, j.ID)
		if len(j.History) == 0 {
			t.Errorf("%s: history not loaded", j.ID)
		}
	}
	// Oldest first, terminal jobs excluded.
	want := []job.ID{"submitted", "queued", "processing"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("unfinished = %v, want %v", ids, want)
	}
	if unfinished[0].ProviderJobID != "cups-1" {
		t.Errorf("submitted job lost its provider job ID: %q", unfinished[0].ProviderJobID)
	}
}

func TestListJobs(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()

	// a (oldest, queued), b (cancelled), c (newest, queued)
	for i, id := range []job.ID{"a", "b", "c"} {
		j := newJob(id, at(i))
		if id == "b" {
			if err := j.Cancel(at(i)); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}

	ids := func(jobs []*job.Job) []job.ID {
		var out []job.ID
		for _, j := range jobs {
			out = append(out, j.ID)
		}
		return out
	}

	tests := []struct {
		name     string
		statuses []job.Status
		limit    int
		want     []job.ID
	}{
		{name: "all, newest first", limit: 10, want: []job.ID{"c", "b", "a"}},
		{name: "limit", limit: 2, want: []job.ID{"c", "b"}},
		{name: "by status", statuses: []job.Status{job.StatusQueued}, limit: 10, want: []job.ID{"c", "a"}},
		{name: "no match", statuses: []job.Status{job.StatusFailed}, limit: 10, want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := s.ListJobs(ctx, tt.statuses, tt.limit)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(ids(got), tt.want) {
				t.Errorf("ids = %v, want %v", ids(got), tt.want)
			}
			for _, j := range got {
				if len(j.History) == 0 {
					t.Errorf("%s: history not loaded", j.ID)
				}
			}
		})
	}
}

// Times are compared and sorted as text in SQL, so they must sort like the
// instants they represent, including whole seconds versus fractions.
func TestFormatTimeSortsChronologically(t *testing.T) {
	times := []time.Time{
		time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC),
		time.Date(2026, 10, 25, 12, 0, 0, 500_000_000, time.UTC),
		time.Date(2026, 10, 25, 12, 0, 1, 0, time.UTC),
		time.Date(2026, 10, 25, 9, 0, 1, 0, time.FixedZone("BRT", -3*3600)), // 12:00:01Z
	}
	for i := 1; i < len(times); i++ {
		a, b := formatTime(times[i-1]), formatTime(times[i])
		if times[i-1].Before(times[i]) && !(a < b) {
			t.Errorf("%s should sort before %s", a, b)
		}
	}
	if got, err := parseTime(formatTime(times[1])); err != nil || !got.Equal(times[1]) {
		t.Errorf("round trip = %v, %v", got, err)
	}
}
