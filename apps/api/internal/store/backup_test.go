package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
)

const restoredReason = "restored"

// writeBackup backs up a new database that holds the given jobs. The database
// is still open and its rows are in the write-ahead log, as when the API runs.
func writeBackup(t *testing.T, jobs ...*job.Job) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "printhub.db")
	s := openTestStore(t, path)
	defer s.Close()
	saveJobs(t, s, jobs...)

	file := filepath.Join(t.TempDir(), "backup.db")
	if err := Backup(context.Background(), path, file); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	return file
}

func saveJobs(t *testing.T, s *Store, jobs ...*job.Job) {
	t.Helper()
	for _, j := range jobs {
		if err := s.SaveJob(context.Background(), j); err != nil {
			t.Fatal(err)
		}
	}
}

func execSQL(t *testing.T, path, statement string) {
	t.Helper()
	if _, err := openRawDB(t, path).Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "file.db")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// writeChangedSchema creates a database at the current version from migrations
// in which old is replaced by changed.
func writeChangedSchema(t *testing.T, old, changed string) string {
	t.Helper()
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	migrations, replaced := fstest.MapFS{}, 0
	for _, name := range names {
		sql, err := migrationFiles.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		replaced += strings.Count(string(sql), old)
		migrations[filepath.Base(name)] = &fstest.MapFile{Data: []byte(strings.ReplaceAll(string(sql), old, changed))}
	}
	if replaced != 1 {
		t.Fatalf("%q is in the migrations %d times, want 1", old, replaced)
	}
	path := filepath.Join(t.TempDir(), "changed.db")
	db := openRawDB(t, path)
	if err := migrate(context.Background(), db, migrations); err != nil {
		t.Fatal(err)
	}
	db.Close()
	return path
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func fileNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// activeDB creates a closed database with one job, "current".
func activeDB(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "printhub.db")
	s := openTestStore(t, path)
	defer s.Close()
	saveJobs(t, s, newJob("current", t0))
	return path
}

func TestRestoreFailsOnlyUnfinishedJobs(t *testing.T) {
	ctx := context.Background()
	unfinished := job.UnfinishedStatuses()
	finished := []job.Status{job.StatusCompleted, job.StatusFailed, job.StatusCancelled}
	var jobs []*job.Job
	for i, status := range slices.Concat(unfinished, finished) {
		j := newJob(job.ID(status), at(i))
		if status != job.StatusQueued {
			j.Status = status
			j.History = append(j.History, job.Transition{Status: status, At: at(i + 1)})
		}
		jobs = append(jobs, j)
	}
	path := activeDB(t)
	if _, err := Restore(ctx, writeBackup(t, jobs...), path, restoredReason); err != nil {
		t.Fatalf("Restore: %v", err)
	}

	s := openTestStore(t, path)
	defer s.Close()
	for _, want := range jobs {
		got, err := s.GetJob(ctx, want.ID)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(finished, want.Status) {
			if !reflect.DeepEqual(got, want) {
				t.Errorf("finished job changed:\n got %+v\nwant %+v", got, want)
			}
		} else if got.Status != job.StatusFailed || got.FailureReason != restoredReason {
			t.Errorf("%s job came back as %s (%q)", want.Status, got.Status, got.FailureReason)
		}
	}
}

func TestRestoreKeepsUsersAndThePreviousDatabase(t *testing.T) {
	ctx := context.Background()
	path := activeDB(t)
	s := openTestStore(t, path)
	if _, err := s.CreateFirstAccount(ctx, "maria", "hash", "token", t0, at(1)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "backup.db")
	if err := Backup(ctx, path, file); err != nil {
		t.Fatal(err)
	}
	saveJobs(t, s, newJob("after-backup", at(1)))
	s.Close()

	previousDir, err := Restore(ctx, file, path, restoredReason)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}

	restored := openTestStore(t, path)
	defer restored.Close()
	if _, hash, err := restored.UserByName(ctx, "maria"); err != nil || hash != "hash" {
		t.Errorf("user after restore: hash %q, err %v", hash, err)
	}
	if _, err := restored.GetJob(ctx, "after-backup"); !errors.Is(err, job.ErrNotFound) {
		t.Errorf("job newer than the backup: err = %v, want ErrNotFound", err)
	}
	previous := openTestStore(t, filepath.Join(previousDir, "printhub.db"))
	defer previous.Close()
	if _, err := previous.GetJob(ctx, "after-backup"); err != nil {
		t.Errorf("previous database lost a job: %v", err)
	}
}

func TestRestoreRefusesBadBackups(t *testing.T) {
	good := readFile(t, writeBackup(t, newJob("j1", t0)))
	files := map[string]string{
		"missing":       filepath.Join(t.TempDir(), "missing.db"),
		"folder":        t.TempDir(),
		"text":          writeFile(t, bytes.Repeat([]byte("not a database "), 1000)),
		"another app":   writeFile(t, nil),
		"newer version": writeFile(t, good),
	}
	for _, statement := range []string{
		"DROP TABLE sessions", "DROP TABLE users", "DROP TABLE job_transitions", "DROP TABLE printer_photos",
		"DROP INDEX jobs_status", "ALTER TABLE users DROP COLUMN password_hash",
	} {
		files[statement] = writeFile(t, good)
		execSQL(t, files[statement], statement)
	}
	// Same names, but another type, constraint, reference or extra object.
	for _, change := range [][2]string{
		{"created_at TEXT    NOT NULL, -- RFC 3339, UTC\n    expires_at", "created_at INTEGER NOT NULL,\n    expires_at"},
		{"UNIQUE COLLATE NOCASE", "UNIQUE"},
		{"CHECK (duplex IN (0, 1))", "CHECK (duplex IN (0))"},
		{"REFERENCES jobs (id) ON DELETE CASCADE", "REFERENCES jobs (id)"},
		{"ON jobs (status)", "ON jobs (printer_id)"},
		{"DEFAULT ''", "DEFAULT '?'"},
		{"COLLATE NOCASE UNIQUE", "COLLATE NOCASE"},
	} {
		files[change[1]] = writeChangedSchema(t, change[0], change[1])
	}
	files["trigger"] = writeFile(t, good)
	execSQL(t, files["trigger"], `CREATE TRIGGER t AFTER INSERT ON users BEGIN DELETE FROM users; END`)
	execSQL(t, files["another app"], `CREATE TABLE notes (id INTEGER)`)
	execSQL(t, files["newer version"], `INSERT INTO schema_migrations VALUES (999, 'future', '')`)

	// Cut at every page and at random places.
	const pageSize = 4096
	rng := rand.New(rand.NewPCG(20261228, 1))
	for size := 0; size < len(good); size += pageSize {
		for _, cut := range []int{size, size + 1 + rng.IntN(pageSize-1)} {
			files[fmt.Sprintf("cut at %d", cut)] = writeFile(t, good[:cut])
		}
	}

	path := activeDB(t)
	before := readFile(t, path)
	folder := fileNames(t, filepath.Dir(path))
	for name, file := range files {
		if _, err := Restore(context.Background(), file, path, restoredReason); err == nil {
			t.Fatalf("%s: Restore accepted it", name)
		}
		if !bytes.Equal(before, readFile(t, path)) {
			t.Fatalf("%s: the current database changed", name)
		}
		if got := fileNames(t, filepath.Dir(path)); !slices.Equal(got, folder) {
			t.Fatalf("%s: left files behind: %v", name, got)
		}
	}
}

// Backups of every released version must keep working.
func TestRestoreUpdatesAnOlderSchema(t *testing.T) {
	ctx := context.Background()
	names, err := fs.Glob(migrationFiles, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for version := 1; version < len(names); version++ {
		file := filepath.Join(t.TempDir(), "old.db")
		db := openRawDB(t, file)
		migrations := fstest.MapFS{}
		for _, name := range names[:version] {
			sql, err := migrationFiles.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			migrations[filepath.Base(name)] = &fstest.MapFile{Data: sql}
		}
		if err := migrate(ctx, db, migrations); err != nil {
			t.Fatal(err)
		}
		if version >= 2 {
			old := &Store{db: db}
			if _, err := old.CreateFirstAccount(ctx, "maria", "hash", "token", t0, at(1)); err != nil {
				t.Fatal(err)
			}
			saveJobs(t, old, newJob("j1", t0))
		}
		db.Close()

		path := filepath.Join(t.TempDir(), "printhub.db")
		if _, err := Restore(ctx, file, path, restoredReason); err != nil {
			t.Fatalf("version %d: Restore: %v", version, err)
		}
		s := openTestStore(t, path)
		defer s.Close()
		if version >= 2 {
			if _, _, err := s.UserByName(ctx, "maria"); err != nil {
				t.Errorf("version %d: account: %v", version, err)
			}
			if _, err := s.GetJob(ctx, "j1"); err != nil {
				t.Errorf("version %d: job: %v", version, err)
			}
		} else if _, err := s.CreateFirstAccount(ctx, "maria", "hash", "token", t0, at(1)); err != nil {
			t.Errorf("version %d: the newer tables are missing: %v", version, err)
		}
		if err := s.CreatePrinter(ctx, "p", "Office", "laser", t0); err != nil {
			t.Errorf("version %d: the newer tables are missing: %v", version, err)
		}
	}
}

func TestRestoreRefusesWhileTheDatabaseIsOpen(t *testing.T) {
	ctx := context.Background()
	path := activeDB(t)
	running := openTestStore(t, path)
	defer running.Close()

	if _, err := Restore(ctx, writeBackup(t), path, restoredReason); !errors.Is(err, ErrInUse) {
		t.Fatalf("err = %v, want ErrInUse", err)
	}
	if _, err := running.GetJob(ctx, "current"); err != nil {
		t.Errorf("the open database lost its job: %v", err)
	}
}

// The versions before the lock file open the database without taking the lock.
func TestRestoreRefusesWhileAnOlderVersionRuns(t *testing.T) {
	ctx := context.Background()
	path := activeDB(t)
	running, err := openMigrated(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	before := readFile(t, path)
	folder := fileNames(t, filepath.Dir(path))

	if _, err := Restore(ctx, writeBackup(t), path, restoredReason); !errors.Is(err, ErrInUse) {
		t.Fatalf("err = %v, want ErrInUse", err)
	}
	if !bytes.Equal(before, readFile(t, path)) {
		t.Error("the open database changed")
	}
	if got := fileNames(t, filepath.Dir(path)); !slices.Equal(got, folder) {
		t.Errorf("files = %v, want %v", got, folder)
	}
}

// An API that starts during a restore must wait and use the restored file, not
// the one that is being replaced.
func TestOpenDuringARestoreUsesTheRestoredDatabase(t *testing.T) {
	ctx := context.Background()
	file := writeBackup(t, newJob("restored", t0))
	for round := range 10 {
		path := activeDB(t)
		done := make(chan error, 1)
		go func() {
			_, err := Restore(ctx, file, path, restoredReason)
			done <- err
		}()
		// The staging folder shows that the restore has started.
		for len(fileNames(t, filepath.Dir(path))) < 3 {
			time.Sleep(time.Millisecond)
		}

		s := openTestStore(t, path)
		if _, err := s.GetJob(ctx, "restored"); err != nil {
			t.Errorf("round %d: the API opened the replaced database: %v", round, err)
		}
		s.Close()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
}

func TestFileNamesAreLiteral(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"file:snapshot.db", "what?mode=ro.db", "50%25 #1.db", "it's.db", ":memory:"} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			saved := openTestStore(t, "active.db")
			saveJobs(t, saved, newJob("j1", t0))
			saved.Close()

			if err := Backup(ctx, "active.db", name); err != nil {
				t.Fatalf("Backup: %v", err)
			}
			if _, err := Restore(ctx, name, filepath.Join("restored", name), restoredReason); err != nil {
				t.Fatalf("Restore: %v", err)
			}
			s := openTestStore(t, filepath.Join("restored", name))
			defer s.Close()
			if _, err := s.GetJob(ctx, "j1"); err != nil {
				t.Error(err)
			}
			want := []string{"active.db", "active.db.lock", name, "restored"}
			slices.Sort(want)
			if got := fileNames(t, "."); !slices.Equal(got, want) {
				t.Errorf("files = %v, want %v", got, want)
			}
		})
	}
}

func TestRestoreReplacesADamagedDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "printhub.db")
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.WriteFile(p, bytes.Repeat([]byte("damaged "), 1000), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	previousDir, err := Restore(ctx, writeBackup(t, newJob("j1", t0)), path, restoredReason)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	s := openTestStore(t, path)
	defer s.Close()
	if _, err := s.GetJob(ctx, "j1"); err != nil {
		t.Errorf("restored job: %v", err)
	}
	if !bytes.HasPrefix(readFile(t, filepath.Join(previousDir, "printhub.db")), []byte("damaged ")) {
		t.Error("the damaged database was not kept")
	}
}

func TestBackupRefusesToOverwriteOrInvent(t *testing.T) {
	ctx := context.Background()
	file := writeBackup(t)
	before := readFile(t, file)
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v, err %v, want 0600", info.Mode(), err)
	}
	if err := Backup(ctx, activeDB(t), file); err == nil || !bytes.Equal(before, readFile(t, file)) {
		t.Errorf("an existing backup was replaced (err %v)", err)
	}

	missing := filepath.Join(t.TempDir(), "printhub.db")
	if err := Backup(ctx, missing, filepath.Join(t.TempDir(), "new.db")); err == nil {
		t.Error("a missing database was backed up")
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("the missing database was created")
	}
}
