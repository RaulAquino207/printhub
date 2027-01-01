package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
)

// SetPrinterPhoto saves or replaces the photo of a printer and returns its
// version, or printer.ErrNotFound.
func (s *Store) SetPrinterPhoto(ctx context.Context, id printer.ID, contentType string, data []byte, now time.Time) (version string, err error) {
	version = formatTime(now)
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO printer_photos (printer_id, content_type, updated_at, data)
		 SELECT id, ?, ?, ? FROM printers WHERE id = ?
		 ON CONFLICT (printer_id) DO UPDATE SET
			content_type = excluded.content_type, updated_at = excluded.updated_at, data = excluded.data`,
		contentType, version, data, id,
	)
	if err != nil {
		return "", fmt.Errorf("set photo of printer %s: %w", id, err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return "", fmt.Errorf("set photo of printer %s: %w", id, err)
	} else if n == 0 {
		return "", printer.ErrNotFound
	}
	return version, nil
}

// PrinterPhoto returns the photo of a printer, or printer.ErrPhotoNotFound.
func (s *Store) PrinterPhoto(ctx context.Context, id printer.ID) (printer.Photo, error) {
	var p printer.Photo
	err := s.db.QueryRowContext(ctx,
		`SELECT content_type, updated_at, data FROM printer_photos WHERE printer_id = ?`, id,
	).Scan(&p.ContentType, &p.Version, &p.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return printer.Photo{}, printer.ErrPhotoNotFound
	}
	if err != nil {
		return printer.Photo{}, fmt.Errorf("get photo of printer %s: %w", id, err)
	}
	return p, nil
}

// DeletePrinterPhoto removes the photo of a printer, if it has one, or returns
// printer.ErrNotFound.
func (s *Store) DeletePrinterPhoto(ctx context.Context, id printer.ID) error {
	return s.inTx(ctx, "delete photo of printer "+string(id), func(tx *sql.Tx) error {
		var exists bool
		err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM printers WHERE id = ?)`, id).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return printer.ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM printer_photos WHERE printer_id = ?`, id)
		return err
	})
}
