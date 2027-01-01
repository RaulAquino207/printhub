package store

import (
	"bytes"
	"context"
	"errors"
	"math/rand/v2"
	"path/filepath"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

func setPhoto(t *testing.T, s *Store, id printer.ID, contentType string, data []byte, second int) string {
	t.Helper()
	version, err := s.SetPrinterPhoto(context.Background(), id, contentType, data, at(second))
	if err != nil {
		t.Fatal(err)
	}
	return version
}

// checkPhotoVersion compares the version everywhere it is reported: the
// printer, the list of printers, the job "j1" and the list of jobs.
func checkPhotoVersion(t *testing.T, s *Store, id printer.ID, want string) {
	t.Helper()
	ctx := context.Background()
	config, err := s.GetPrinter(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	list, err := s.ListPrinters(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, listed := range list {
		if listed.ID == id && listed.PhotoVersion != want {
			t.Errorf("listed printer: version %q, want %q", listed.PhotoVersion, want)
		}
		if listed.ID != id && listed.PhotoVersion != "" {
			t.Errorf("printer %s got the photo of %s", listed.ID, id)
		}
	}
	if config.PhotoVersion != want {
		t.Errorf("printer: version %q, want %q", config.PhotoVersion, want)
	}
	checkJobPhotoVersion(t, s, want)
}

func checkJobPhotoVersion(t *testing.T, s *Store, want string) {
	t.Helper()
	ctx := context.Background()
	j, err := s.GetJob(ctx, "j1")
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := s.ListJobs(ctx, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 || j.PhotoVersion != want || jobs[0].PhotoVersion != want {
		t.Errorf("job: version %q, listed %d; want %q", j.PhotoVersion, len(jobs), want)
	}
}

func TestPrinterPhoto(t *testing.T) {
	ctx := context.Background()
	s := openPrinterStore(t)
	saveJobs(t, s, newJobFor("j1", "a"))
	checkPhotoVersion(t, s, "a", "")
	if _, err := s.PrinterPhoto(ctx, "a"); !errors.Is(err, printer.ErrPhotoNotFound) {
		t.Errorf("no photo yet: err = %v, want ErrPhotoNotFound", err)
	}

	first := setPhoto(t, s, "a", "image/png", []byte("first"), 1)
	checkPhotoVersion(t, s, "a", first)
	second := setPhoto(t, s, "a", "image/jpeg", []byte("second"), 2)
	checkPhotoVersion(t, s, "a", second)
	if first == second {
		t.Errorf("both photos have the version %q", first)
	}
	got, err := s.PrinterPhoto(ctx, "a")
	if err != nil || got.ContentType != "image/jpeg" || got.Version != second || string(got.Data) != "second" {
		t.Errorf("photo = %+v, %v; want the second one", got, err)
	}

	for range 2 { // removing what is not there is fine
		if err := s.DeletePrinterPhoto(ctx, "a"); err != nil {
			t.Fatal(err)
		}
		checkPhotoVersion(t, s, "a", "")
	}
}

func TestPhotoOfAMissingPrinter(t *testing.T) {
	ctx := context.Background()
	s := openPrinterStore(t)
	if _, err := s.SetPrinterPhoto(ctx, "nope", "image/png", []byte("x"), t0); !errors.Is(err, printer.ErrNotFound) {
		t.Errorf("set: err = %v, want ErrNotFound", err)
	}
	if err := s.DeletePrinterPhoto(ctx, "nope"); !errors.Is(err, printer.ErrNotFound) {
		t.Errorf("delete: err = %v, want ErrNotFound", err)
	}
	if _, err := s.PrinterPhoto(ctx, "nope"); !errors.Is(err, printer.ErrPhotoNotFound) {
		t.Errorf("get: err = %v, want ErrPhotoNotFound", err)
	}
}

func TestDeletingAPrinterDeletesItsPhoto(t *testing.T) {
	ctx := context.Background()
	s := openPrinterStore(t)
	j := newJobFor("j1", "a")
	j.Cancel(at(1))
	saveJobs(t, s, j)
	setPhoto(t, s, "a", "image/png", []byte("photo"), 1)

	if err := s.DeletePrinter(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PrinterPhoto(ctx, "a"); !errors.Is(err, printer.ErrPhotoNotFound) {
		t.Errorf("err = %v, want ErrPhotoNotFound", err)
	}
	checkJobPhotoVersion(t, s, "")
}

func TestRestoreBringsThePhotosBack(t *testing.T) {
	ctx := context.Background()
	photo := make([]byte, printer.MaxPhotoBytes)
	rng := rand.New(rand.NewPCG(20261229, 1))
	for i := range photo {
		photo[i] = byte(rng.Uint32())
	}
	path := filepath.Join(t.TempDir(), "printhub.db")
	s := openTestStore(t, path)
	if err := s.CreatePrinter(ctx, "a", "Office", "", t0); err != nil {
		t.Fatal(err)
	}
	version := setPhoto(t, s, "a", "image/webp", photo, 1)
	file := filepath.Join(t.TempDir(), "backup.db")
	if err := Backup(ctx, path, file); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePrinterPhoto(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	if _, err := Restore(ctx, file, path, restoredReason); err != nil {
		t.Fatal(err)
	}
	s = openTestStore(t, path)
	defer s.Close()
	got, err := s.PrinterPhoto(ctx, "a")
	if err != nil || got.ContentType != "image/webp" || got.Version != version || !bytes.Equal(got.Data, photo) {
		t.Errorf("restored photo: %s %s, %d bytes, %v", got.ContentType, got.Version, len(got.Data), err)
	}
}
