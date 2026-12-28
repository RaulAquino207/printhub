// Package store persists PrintHub data in SQLite.
package store

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver (pure Go, no cgo)
)

// Store is the SQLite-backed persistence layer. It is safe for concurrent use.
type Store struct {
	db   *sql.DB
	lock *os.File
}

// Open opens (creating if needed) the database file at path, configures the
// connection and applies pending migrations. If a restore is replacing the
// file, it waits.
func Open(ctx context.Context, path string) (*Store, error) {
	lock, err := lockFile(path, syscall.LOCK_SH)
	if err != nil {
		return nil, err
	}
	db, err := openMigrated(ctx, path)
	if err != nil {
		lock.Close()
		return nil, err
	}
	return &Store{db: db, lock: lock}, nil
}

// lockFile locks the database at path until the returned file is closed.
// Every open Store shares the lock; a restore needs it alone.
func lockFile(path string, how int) (*os.File, error) {
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock %s: %w", path, err)
	}
	return f, nil
}

func openMigrated(ctx context.Context, path string) (*sql.DB, error) {
	// The driver runs these on every new connection.
	params := url.Values{
		// Write-ahead log: readers do not block the writer and vice versa,
		// and a crash cannot leave a half-written transaction.
		"_journal_mode": {"WAL"},
		// Wait up to 5 s for a lock instead of failing at once with SQLITE_BUSY.
		"_busy_timeout": {"5000"},
		// SQLite does not enforce REFERENCES unless asked to, per connection.
		"_foreign_keys": {"1"},
		// With WAL, NORMAL is durable against application crashes; only a
		// power loss can drop the last transactions. FULL syncs on every commit.
		"_synchronous": {"NORMAL"},
		// Take the write lock when a transaction begins, not at its first
		// write, avoiding lock-upgrade failures between transactions.
		"_txlock": {"immediate"},
	}
	db, err := openFile(path, params)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	// SQLite allows a single writer. One connection serializes all access,
	// which removes lock contention entirely and is plenty for PrintHub's load.
	// Consequence: never start a query while the rows of another are still open
	// in the same flow, or it waits forever for the only connection.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	migrations, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(ctx, db, migrations); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate %s: %w", path, err)
	}

	return db, nil
}

// openFile passes path as a URL, because the driver gives "?" and a leading
// "file:" in a plain path a special meaning.
func openFile(path string, params url.Values) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := url.URL{Scheme: "file", Path: abs, RawQuery: params.Encode()}
	return sql.Open("sqlite", dsn.String())
}

// Close releases the database. With WAL, closing the last connection also
// checkpoints the log into the main database file.
func (s *Store) Close() error {
	defer s.lock.Close()
	return s.db.Close()
}

// timeLayout is RFC 3339 in UTC with a fixed nine-digit fraction. Fixed
// width matters: SQL compares and sorts these strings as text, and
// time.RFC3339Nano trims trailing zeros, which would order "…:00.5Z" before
// "…:00Z".
const timeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// Times are stored as text in UTC: sortable, readable with the sqlite3 CLI,
// and free of Go's monotonic clock reading.
func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

// parseTime accepts any RFC 3339 fraction length, including rows written
// before timeLayout was fixed-width.
func parseTime(s string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, s)
}
