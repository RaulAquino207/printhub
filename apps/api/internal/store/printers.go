package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

// PrintServerURL returns the address of the print server, or "" when it is not
// configured.
func (s *Store) PrintServerURL(ctx context.Context) (string, error) {
	url, err := printServerURL(ctx, s.db)
	if err != nil {
		return "", fmt.Errorf("get print server: %w", err)
	}
	return url, nil
}

// SetPrintServerURL saves the address of the print server. Changing it returns
// printer.ErrActiveJobs while any job is unfinished.
func (s *Store) SetPrintServerURL(ctx context.Context, url string, now time.Time) error {
	return s.inTx(ctx, "set print server", func(tx *sql.Tx) error {
		current, err := printServerURL(ctx, tx)
		if err != nil || current == url {
			return err
		}
		if err := refuseUnfinishedJobs(ctx, tx, ""); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO print_server (id, url, updated_at) VALUES (1, ?, ?)
			 ON CONFLICT (id) DO UPDATE SET url = excluded.url, updated_at = excluded.updated_at`,
			url, formatTime(now),
		)
		return err
	})
}

// selectPrinters also reads the print server, so that a destination never mixes
// the queue and the server of different moments.
const selectPrinters = `
	SELECT id, name, COALESCE(queue_name, ''), COALESCE((SELECT url FROM print_server), ''),
		COALESCE((SELECT updated_at FROM printer_photos WHERE printer_id = printers.id), '')
	FROM printers`

func scanPrinter(row scanner) (printer.Config, error) {
	var c printer.Config
	err := row.Scan(&c.ID, &c.Name, &c.Destination.Queue, &c.Destination.Server, &c.PhotoVersion)
	return c, err
}

// ListPrinters returns every registered printer, ordered by name.
func (s *Store) ListPrinters(ctx context.Context) ([]printer.Config, error) {
	rows, err := s.db.QueryContext(ctx, selectPrinters+` ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, fmt.Errorf("list printers: %w", err)
	}
	defer rows.Close()

	var configs []printer.Config
	for rows.Next() {
		c, err := scanPrinter(rows)
		if err != nil {
			return nil, fmt.Errorf("list printers: %w", err)
		}
		configs = append(configs, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list printers: %w", err)
	}
	return configs, nil
}

// GetPrinter returns the printer with the given ID, or printer.ErrNotFound.
func (s *Store) GetPrinter(ctx context.Context, id printer.ID) (printer.Config, error) {
	c, err := scanPrinter(s.db.QueryRowContext(ctx, selectPrinters+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return printer.Config{}, printer.ErrNotFound
	}
	if err != nil {
		return printer.Config{}, fmt.Errorf("get printer %s: %w", id, err)
	}
	return c, nil
}

// CreatePrinter saves a new printer, linked to queue unless it is "". It
// returns printer.ErrQueueTaken when another printer has the queue.
func (s *Store) CreatePrinter(ctx context.Context, id printer.ID, name, queue string, now time.Time) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO printers (id, name, queue_name, created_at, updated_at) VALUES (?, ?, NULLIF(?, ''), ?, ?)`,
		id, name, queue, formatTime(now), formatTime(now),
	)
	if err != nil {
		return fmt.Errorf("create printer: %w", queueTaken(err))
	}
	return nil
}

// UpdatePrinter replaces the name and the queue of a printer; queue "" unlinks
// it. It returns printer.ErrNotFound, printer.ErrQueueTaken or, when the queue
// changes while the printer has an unfinished job, printer.ErrActiveJobs.
func (s *Store) UpdatePrinter(ctx context.Context, id printer.ID, name, queue string, now time.Time) error {
	return s.inTx(ctx, "update printer", func(tx *sql.Tx) error {
		var current string
		err := tx.QueryRowContext(ctx, `SELECT COALESCE(queue_name, '') FROM printers WHERE id = ?`, id).Scan(&current)
		if errors.Is(err, sql.ErrNoRows) {
			return printer.ErrNotFound
		}
		if err != nil {
			return err
		}
		if printer.QueueKey(current) != printer.QueueKey(queue) {
			if err := refuseUnfinishedJobs(ctx, tx, id); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE printers SET name = ?, queue_name = NULLIF(?, ''), updated_at = ? WHERE id = ?`,
			name, queue, formatTime(now), id,
		)
		return queueTaken(err)
	})
}

// DeletePrinter removes a printer with its photo and keeps its jobs. It returns
// printer.ErrNotFound, or printer.ErrActiveJobs while it has an unfinished job.
func (s *Store) DeletePrinter(ctx context.Context, id printer.ID) error {
	return s.inTx(ctx, "delete printer", func(tx *sql.Tx) error {
		if err := refuseUnfinishedJobs(ctx, tx, id); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM printers WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return printer.ErrNotFound
		}
		return nil
	})
}

// inTx runs fn in a transaction, committed only when fn succeeds. Transactions
// take the write lock when they begin, so what fn checks is still true when it
// writes.
func (s *Store) inTx(ctx context.Context, action string, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return fmt.Errorf("%s: %w", action, err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("%s: commit: %w", action, err)
	}
	return nil
}

// rowQuerier is satisfied by both *sql.DB and *sql.Tx.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func printServerURL(ctx context.Context, q rowQuerier) (string, error) {
	var url string
	err := q.QueryRowContext(ctx, `SELECT url FROM print_server`).Scan(&url)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return url, err
}

// refuseUnfinishedJobs returns printer.ErrActiveJobs when the printer, or any
// printer if id is "", has an unfinished job.
func refuseUnfinishedJobs(ctx context.Context, tx *sql.Tx, id printer.ID) error {
	args := []any{id, id}
	unfinished := job.UnfinishedStatuses()
	for _, st := range unfinished {
		args = append(args, st)
	}
	var exists bool
	err := tx.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM jobs WHERE (? = '' OR printer_id = ?) AND status IN (`+placeholders(len(unfinished))+`))`,
		args...,
	).Scan(&exists)
	if err != nil {
		return err
	}
	if exists {
		return printer.ErrActiveJobs
	}
	return nil
}

// queueTaken turns a repeated queue_name, the only UNIQUE column that callers
// choose, into printer.ErrQueueTaken.
func queueTaken(err error) error {
	var sqliteErr *sqlite.Error
	if errors.As(err, &sqliteErr) && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE {
		return printer.ErrQueueTaken
	}
	return err
}
