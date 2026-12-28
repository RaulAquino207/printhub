package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// ErrInUse is returned when a restore finds the database open in a running API.
var ErrInUse = errors.New("the database is in use: stop the app first")

// Backup writes a copy of the database at path to a new file. It is safe
// while the API is running.
func Backup(ctx context.Context, path, backupPath string) error {
	db, err := openHealthy(ctx, path)
	if err != nil {
		return err
	}
	defer db.Close()

	// SQLite would read a leading "file:" as a URL.
	backupPath, err = filepath.Abs(backupPath)
	if err != nil {
		return err
	}
	// SQLite fills an empty file, so creating it here sets its permissions
	// and refuses to replace an older backup.
	f, err := os.OpenFile(backupPath, os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, backupPath); err != nil {
		os.Remove(backupPath)
		return fmt.Errorf("write %s: %w", backupPath, err)
	}
	return nil
}

// Restore replaces the database at path with a backup and returns the folder
// that keeps the replaced one. Unfinished jobs come back as failed with
// failReason, so nothing old is printed. The database at path is untouched
// until the backup has been checked and prepared next to it.
func Restore(ctx context.Context, backupPath, path, failReason string) (previousDir string, err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	lock, err := lockFile(path, syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return "", ErrInUse
	}
	if err != nil {
		return "", err
	}
	defer lock.Close()

	staging, err := os.MkdirTemp(dir, "restore-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)

	staged := filepath.Join(staging, "printhub.db")
	if err := Backup(ctx, backupPath, staged); err != nil {
		return "", err
	}
	if err := prepare(ctx, staged, failReason); err != nil {
		return "", fmt.Errorf("prepare %s: %w", backupPath, err)
	}
	if err := closeWAL(ctx, staged); err != nil {
		return "", fmt.Errorf("prepare %s: %w", backupPath, err)
	}

	// Versions older than the lock file do not take the lock, but SQLite sees
	// them. Other errors mean a damaged database, which a restore must replace.
	if err := closeWAL(ctx, path); errors.Is(err, ErrInUse) {
		return "", err
	}
	previousDir, err = os.MkdirTemp(dir, "before-restore-*")
	if err != nil {
		return "", err
	}
	if err := swap(staged, path, previousDir); err != nil {
		return "", fmt.Errorf("%w (your previous data is in %s or %s)", err, path, previousDir)
	}
	return previousDir, nil
}

// openHealthy opens a PrintHub database without migrating it, after checking
// that it is complete.
func openHealthy(ctx context.Context, path string) (*sql.DB, error) {
	// SQLite would create a missing file.
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	db, err := openFile(path, url.Values{"_busy_timeout": {"5000"}})
	if err != nil {
		return nil, err
	}
	if err := checkHealth(ctx, db, info.Size()); err != nil {
		db.Close()
		return nil, fmt.Errorf("%s is not a usable PrintHub database: %w", path, err)
	}
	return db, nil
}

func checkHealth(ctx context.Context, db *sql.DB, size int64) error {
	// SQLite reads a cut last page as if it ended in zeros.
	var pageSize int64
	if err := db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err != nil {
		return err
	}
	if size%pageSize != 0 {
		return errors.New("the file is incomplete")
	}

	var result string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New(result)
	}

	var version int
	return db.QueryRowContext(ctx, `SELECT version FROM schema_migrations LIMIT 1`).Scan(&version)
}

// closeWAL moves the write-ahead log into the database file, so that the file
// is complete on its own. SQLite refuses while anything else has it open.
func closeWAL(ctx context.Context, path string) error {
	db, err := openFile(path, url.Values{"mode": {"rw"}}) // do not create it
	if err != nil {
		return err
	}
	defer db.Close()

	_, err = db.ExecContext(ctx, `PRAGMA journal_mode = DELETE`)
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY {
		return ErrInUse
	}
	return err
}

// prepare migrates the staged database, checks its schema and fails its
// unfinished jobs.
func prepare(ctx context.Context, path, failReason string) error {
	s, err := Open(ctx, path)
	if err != nil {
		return err
	}
	defer s.Close()

	if err := s.checkSchema(ctx, path+".empty"); err != nil {
		return err
	}
	jobs, err := s.ListUnfinished(ctx)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if err := j.Fail(failReason, time.Now()); err != nil {
			return err
		}
		if err := s.SaveJob(ctx, j); err != nil {
			return err
		}
	}
	return nil
}

// checkSchema compares every definition with those of a new database, created
// at emptyPath. SQLite keeps their exact text, and migrations never change
// once applied, so equal schemas have equal text.
func (s *Store) checkSchema(ctx context.Context, emptyPath string) error {
	empty, err := Open(ctx, emptyPath)
	if err != nil {
		return err
	}
	defer empty.Close()

	const query = `SELECT group_concat(line, char(10)) FROM (
		SELECT name || ' ' || COALESCE(sql, '') AS line FROM sqlite_schema ORDER BY line)`
	var got, want string
	if err := s.db.QueryRowContext(ctx, query).Scan(&got); err != nil {
		return err
	}
	if err := empty.db.QueryRowContext(ctx, query).Scan(&want); err != nil {
		return err
	}
	if got != want {
		return errors.New("its tables are not the ones PrintHub uses")
	}
	return nil
}

// swap moves the database at path into previousDir and staged into its place.
// Log files left behind would be applied to the new database.
func swap(staged, path, previousDir string) error {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		err := os.Rename(p, filepath.Join(previousDir, filepath.Base(p)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Rename(staged, path)
}
