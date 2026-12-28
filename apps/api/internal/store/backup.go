package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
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
	staging, err := os.MkdirTemp(dir, "restore-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)

	staged := filepath.Join(staging, "printhub.db")
	if err := Backup(ctx, backupPath, staged); err != nil {
		return "", err
	}
	if err := failUnfinished(ctx, staged, failReason); err != nil {
		return "", fmt.Errorf("prepare %s: %w", backupPath, err)
	}
	if err := foldWAL(ctx, staged); err != nil {
		return "", fmt.Errorf("prepare %s: %w", backupPath, err)
	}

	// Other errors mean a damaged database, which a restore must still replace.
	if err := foldWAL(ctx, path); errors.Is(err, ErrInUse) {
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
	db, err := sql.Open("sqlite", path+"?_busy_timeout=5000")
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

func failUnfinished(ctx context.Context, path, reason string) error {
	s, err := Open(ctx, path)
	if err != nil {
		return err
	}
	defer s.Close()

	jobs, err := s.ListUnfinished(ctx)
	if err != nil {
		return err
	}
	for _, j := range jobs {
		if err := j.Fail(reason, time.Now()); err != nil {
			return err
		}
		if err := s.SaveJob(ctx, j); err != nil {
			return err
		}
	}
	return nil
}

// foldWAL moves the write-ahead log into the database file, so that the file
// is complete on its own. SQLite only allows it when no other process has the
// database open.
func foldWAL(ctx context.Context, path string) error {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer db.Close()

	var mode string
	err = db.QueryRowContext(ctx, `PRAGMA journal_mode = DELETE`).Scan(&mode)
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY {
		return ErrInUse
	}
	return err
}

// swap moves the database at path into previousDir and staged into its place.
// The log files only exist if the old database was damaged; left behind, they
// would be applied to the new one.
func swap(staged, path, previousDir string) error {
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		err := os.Rename(p, filepath.Join(previousDir, filepath.Base(p)))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.Rename(staged, path)
}
