package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
)

// HasUsers reports whether there is any account.
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users)`).Scan(&exists); err != nil {
		return false, fmt.Errorf("check users: %w", err)
	}
	return exists, nil
}

// CreateFirstAccount saves the only account and its first session together, or
// returns auth.ErrSetupClosed when there is already an account.
func (s *Store) CreateFirstAccount(ctx context.Context, username, passwordHash, tokenHash string, now, expires time.Time) (auth.User, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return auth.User{}, fmt.Errorf("create account: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx,
		`INSERT INTO users (username, password_hash, created_at)
		 SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM users)`,
		username, passwordHash, formatTime(now),
	)
	if err != nil {
		return auth.User{}, fmt.Errorf("create account: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return auth.User{}, fmt.Errorf("create account: %w", err)
	} else if n == 0 {
		return auth.User{}, auth.ErrSetupClosed
	}
	id, err := res.LastInsertId()
	if err != nil {
		return auth.User{}, fmt.Errorf("create account: %w", err)
	}
	if _, err := tx.ExecContext(ctx, insertSession, tokenHash, id, formatTime(now), formatTime(expires)); err != nil {
		return auth.User{}, fmt.Errorf("create account: session: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return auth.User{}, fmt.Errorf("create account: commit: %w", err)
	}
	return auth.User{ID: id, Username: username}, nil
}

// ResetAccount deletes every account and session and reports how many of
// each. Jobs stay, with the name of whoever created them.
func (s *Store) ResetAccount(ctx context.Context) (users, sessions int64, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("reset account: %w", err)
	}
	defer tx.Rollback()

	if err := tx.QueryRowContext(ctx,
		`SELECT (SELECT COUNT(*) FROM users), (SELECT COUNT(*) FROM sessions)`,
	).Scan(&users, &sessions); err != nil {
		return 0, 0, fmt.Errorf("reset account: %w", err)
	}
	// Deleting a user deletes its sessions (ON DELETE CASCADE).
	if _, err := tx.ExecContext(ctx, `DELETE FROM users`); err != nil {
		return 0, 0, fmt.Errorf("reset account: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("reset account: commit: %w", err)
	}
	return users, sessions, nil
}

// UserByName returns a user and its password hash, or auth.ErrNotFound.
func (s *Store) UserByName(ctx context.Context, username string) (auth.User, string, error) {
	var (
		u    auth.User
		hash string
	)
	err := s.db.QueryRowContext(ctx,
		`SELECT id, username, password_hash FROM users WHERE username = ?`, username,
	).Scan(&u.ID, &u.Username, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.User{}, "", auth.ErrNotFound
	}
	if err != nil {
		return auth.User{}, "", fmt.Errorf("get user: %w", err)
	}
	return u, hash, nil
}

const insertSession = `INSERT INTO sessions (token_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)`

// CreateSession stores a session by the hash of its token.
func (s *Store) CreateSession(ctx context.Context, tokenHash string, userID int64, now, expires time.Time) error {
	if _, err := s.db.ExecContext(ctx, insertSession, tokenHash, userID, formatTime(now), formatTime(expires)); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

// SessionUser returns the owner of an unexpired session, or auth.ErrNotFound.
// RFC 3339 UTC strings of equal precision compare correctly as text.
func (s *Store) SessionUser(ctx context.Context, tokenHash string, now time.Time) (auth.User, error) {
	var u auth.User
	err := s.db.QueryRowContext(ctx,
		`SELECT u.id, u.username FROM sessions s JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = ? AND s.expires_at > ?`,
		tokenHash, formatTime(now),
	).Scan(&u.ID, &u.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.User{}, auth.ErrNotFound
	}
	if err != nil {
		return auth.User{}, fmt.Errorf("get session: %w", err)
	}
	return u, nil
}

// DeleteSession removes a session; a missing one is not an error.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteExpiredSessions removes sessions expired at now and reports how many.
func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, formatTime(now))
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return res.RowsAffected()
}
