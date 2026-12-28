package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

// First access creates the only account, once, from the web app. The code
// printed in the server log proves that whoever creates it runs the server.

var (
	// ErrSetupClosed means the account already exists, or that it was reset
	// and the API has not been restarted since.
	ErrSetupClosed = errors.New("first access is closed")
	// ErrInvalidSetupCode means the code is not the one in the server log.
	ErrInvalidSetupCode = errors.New("invalid setup code")
)

// Reasons reported for invalid credentials. They are stable codes, not messages.
const (
	ReasonRequired      = "required"
	ReasonInvalidFormat = "invalid_format"
	ReasonTooShort      = "too_short"
	ReasonTooLong       = "too_long"
)

const (
	// minPasswordBytes and maxPasswordBytes bound passwords; bcrypt ignores
	// anything after 72 bytes, so longer passwords are refused instead.
	minPasswordBytes = 8
	maxPasswordBytes = 72
)

var validUsername = regexp.MustCompile(`^[a-z0-9._-]{3,32}$`)

// FieldError is one invalid field and the reason, a Reason* code.
type FieldError struct {
	Field  string
	Reason string
}

// ValidationError lists every invalid field of a new account.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("invalid account: %v", e.Fields)
}

// ValidateCredentials returns every invalid field of a new account. Usernames
// are 3 to 32 characters of a-z, 0-9, ".", "_" or "-"; passwords are 8 to 72 bytes.
func ValidateCredentials(username, password string) []FieldError {
	var fields []FieldError
	switch {
	case username == "":
		fields = append(fields, FieldError{"username", ReasonRequired})
	case !validUsername.MatchString(username):
		fields = append(fields, FieldError{"username", ReasonInvalidFormat})
	}
	switch {
	case password == "":
		fields = append(fields, FieldError{"password", ReasonRequired})
	case len(password) < minPasswordBytes:
		fields = append(fields, FieldError{"password", ReasonTooShort})
	case len(password) > maxPasswordBytes:
		fields = append(fields, FieldError{"password", ReasonTooLong})
	}
	return fields
}

// InitFirstAccess opens first access when there is no account and returns the
// new setup code, or "" when an account exists. Call it once, at startup.
func (s *Service) InitFirstAccess(ctx context.Context) (string, error) {
	hasUsers, err := s.store.HasUsers(ctx)
	if err != nil || hasUsers {
		return "", err
	}
	random := make([]byte, 16)
	rand.Read(random) // never fails: it crashes the program instead

	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	s.setupCode = hex.EncodeToString(random)
	return s.setupCode, nil
}

// FirstAccessOpen reports whether the first account can still be created.
func (s *Service) FirstAccessOpen(ctx context.Context) (bool, error) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupCode == "" {
		return false, nil
	}
	hasUsers, err := s.store.HasUsers(ctx)
	if err != nil {
		return false, err
	}
	if hasUsers {
		s.setupCode = ""
	}
	return !hasUsers, nil
}

// CreateFirstAccount creates the only account and signs it in, returning the
// session token like Login does. It fails with ErrSetupClosed,
// ErrInvalidSetupCode or a *ValidationError, checked in this order, so nothing
// is said about the credentials without the right code.
//
// The lock is held until the account is saved: a request that already passed
// the code check could otherwise create an account after a reset.
func (s *Service) CreateFirstAccount(ctx context.Context, code, username, password string) (string, User, error) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()

	if s.setupCode == "" {
		return "", User{}, ErrSetupClosed
	}
	code = strings.TrimSpace(code) // copied from a log
	if subtle.ConstantTimeCompare([]byte(code), []byte(s.setupCode)) != 1 {
		return "", User{}, ErrInvalidSetupCode
	}
	if fields := ValidateCredentials(username, password); len(fields) > 0 {
		return "", User{}, &ValidationError{Fields: fields}
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", User{}, fmt.Errorf("hash password: %w", err)
	}
	token := newToken()
	now := s.now()
	user, err := s.store.CreateFirstAccount(ctx, username, string(hash), hashToken(token), now, now.Add(SessionTTL))
	if err != nil && !errors.Is(err, ErrSetupClosed) {
		return "", User{}, err // nothing was saved, so the code stays valid
	}
	s.setupCode = ""
	if err != nil {
		return "", User{}, err
	}
	return token, user, nil
}
