// Package auth manages PrintHub users and their sessions: password checks,
// session tokens and their lifetime.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

var (
	// ErrInvalidCredentials is returned for an unknown user or a wrong
	// password, without saying which, so usernames cannot be probed.
	ErrInvalidCredentials = errors.New("invalid username or password")
	// ErrUnauthenticated means the session token is missing, unknown or expired.
	ErrUnauthenticated = errors.New("not authenticated")
	// ErrNotFound is returned by stores when a user or session does not exist.
	ErrNotFound = errors.New("not found")
)

// TooManyAttemptsError means the client typed too many wrong passwords, so this
// one was not checked.
type TooManyAttemptsError struct {
	RetryAfter time.Duration
}

func (e *TooManyAttemptsError) Error() string {
	return fmt.Sprintf("too many wrong passwords, retry in %v", e.RetryAfter)
}

// User is an account allowed to use PrintHub.
type User struct {
	ID       int64
	Username string
}

// Store persists users and sessions. *store.Store satisfies it.
type Store interface {
	HasUsers(ctx context.Context) (bool, error)
	// CreateFirstAccount saves the only account and its first session, or
	// neither. It returns ErrSetupClosed when an account already exists.
	CreateFirstAccount(ctx context.Context, username, passwordHash, tokenHash string, now, expires time.Time) (User, error)
	// UserByName returns ErrNotFound when no user has that name.
	UserByName(ctx context.Context, username string) (User, string, error)
	CreateSession(ctx context.Context, tokenHash string, userID int64, now, expires time.Time) error
	// SessionUser returns ErrNotFound when the session does not exist or has
	// expired at now.
	SessionUser(ctx context.Context, tokenHash string, now time.Time) (User, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) (int64, error)
}

// SessionTTL is how long a session lasts after login.
const SessionTTL = 30 * 24 * time.Hour

// dummyHash is compared against when a user does not exist, so a login takes
// the same time whether or not the username is valid.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("printhub-timing-equalizer"), bcrypt.DefaultCost)

// Service implements first access, login and session checks.
type Service struct {
	store   Store
	now     func() time.Time
	limiter *loginLimiter

	setupMu sync.Mutex
	// setupCode opens first access. It is empty when first access is closed
	// and lives only in memory, so a restart replaces it.
	setupCode string
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now, limiter: newLoginLimiter()}
}

// Login checks the credentials and starts a session. It returns the session
// token, which the caller hands to the client (in a cookie) and never stores.
// A client, such as a network address, that typed too many wrong passwords gets
// a *TooManyAttemptsError.
func (s *Service) Login(ctx context.Context, client, username, password string) (string, User, error) {
	release, wait := s.limiter.reserve(client)
	if release == nil {
		return "", User{}, &TooManyAttemptsError{RetryAfter: wait}
	}
	token, user, err := s.checkLogin(ctx, username, password)
	if !errors.Is(err, ErrInvalidCredentials) {
		release()
	}
	return token, user, err
}

func (s *Service) checkLogin(ctx context.Context, username, password string) (string, User, error) {
	user, hash, err := s.store.UserByName(ctx, username)
	switch {
	case errors.Is(err, ErrNotFound):
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return "", User{}, ErrInvalidCredentials
	case err != nil:
		return "", User{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return "", User{}, ErrInvalidCredentials
	}

	token := newToken()
	now := s.now()
	if err := s.store.CreateSession(ctx, hashToken(token), user.ID, now, now.Add(SessionTTL)); err != nil {
		return "", User{}, fmt.Errorf("create session: %w", err)
	}
	return token, user, nil
}

// Authenticate returns the user owning a valid session token.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrUnauthenticated
	}
	user, err := s.store.SessionUser(ctx, hashToken(token), s.now())
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrUnauthenticated
	}
	return user, err
}

// Logout ends a session. Ending an unknown session is not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.store.DeleteSession(ctx, hashToken(token))
}

// DeleteExpiredSessions removes sessions past their expiry.
func (s *Service) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	return s.store.DeleteExpiredSessions(ctx, s.now())
}

// newToken returns a session token: 26 base32 characters, about 130 random bits.
func newToken() string { return rand.Text() }

// hashToken is what the database stores instead of the token itself: a
// leaked database does not contain usable session tokens. A fast hash is
// enough because tokens are long and random, unlike passwords.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
