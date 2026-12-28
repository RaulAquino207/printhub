package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
)

func TestSessionsExpireAndOnlyHashesAreStored(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()

	svc := auth.NewService(s)
	code, err := svc.InitFirstAccess(ctx)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := svc.CreateFirstAccount(ctx, code, "maria", "correct horse")
	if err != nil {
		t.Fatal(err)
	}

	var stored string
	if err := s.db.QueryRow(`SELECT token_hash FROM sessions`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == token || len(stored) != 64 {
		t.Errorf("token_hash = %q; want a 64-char SHA-256, never the token", stored)
	}

	later := time.Now().Add(auth.SessionTTL + time.Minute)
	if _, err := s.SessionUser(ctx, stored, later); !errors.Is(err, auth.ErrNotFound) {
		t.Errorf("expired session err = %v, want ErrNotFound", err)
	}
	if n, err := s.DeleteExpiredSessions(ctx, later); err != nil || n != 1 {
		t.Errorf("DeleteExpiredSessions = %d, %v; want 1, nil", n, err)
	}
	if _, err := svc.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("after cleanup err = %v, want ErrUnauthenticated", err)
	}
}

func TestUsernamesAreCaseInsensitive(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()

	if _, err := s.CreateFirstAccount(ctx, "maria", "hash", "token", t0, at(1)); err != nil {
		t.Fatal(err)
	}
	if u, _, err := s.UserByName(ctx, "MARIA"); err != nil || u.Username != "maria" {
		t.Errorf("UserByName(MARIA) = %+v, %v; want maria", u, err)
	}
	if _, _, err := s.UserByName(ctx, "nobody"); !errors.Is(err, auth.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

const legacyPassword = "correct horse"

// addLegacyUser saves an account like the versions that allowed several did.
func addLegacyUser(t *testing.T, s *Store, username string) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(legacyPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO users (username, password_hash, created_at) VALUES (?, ?, '')`, username, string(hash)); err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, s *Store, table string) (n int) {
	t.Helper()
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A failure saves nothing and does not spend the setup code.
func TestCreateFirstAccountIsAllOrNothing(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()
	if _, err := s.db.Exec(`CREATE TRIGGER fail BEFORE INSERT ON sessions BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}

	svc := auth.NewService(s)
	code, err := svc.InitFirstAccess(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if _, _, err := svc.CreateFirstAccount(ctx, code, "maria", "correct horse"); err == nil {
		t.Fatal("CreateFirstAccount succeeded without its session")
	}
	if users, sessions := countRows(t, s, "users"), countRows(t, s, "sessions"); users != 0 || sessions != 0 {
		t.Errorf("left %d users and %d sessions, want the account rolled back", users, sessions)
	}

	if _, err := s.db.Exec(`DROP TRIGGER fail`); err != nil {
		t.Fatal(err)
	}
	token, user, err := svc.CreateFirstAccount(ctx, code, "maria", "correct horse")
	if err != nil {
		t.Fatalf("second try with the same code: %v", err)
	}
	if got, err := svc.Authenticate(ctx, token); err != nil || got != user {
		t.Errorf("Authenticate = %+v, %v; want %+v", got, err, user)
	}
}

func TestLegacyAccountsKeepWorking(t *testing.T) {
	ctx := context.Background()
	for existing := 1; existing <= 2; existing++ {
		s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
		defer s.Close()
		for i := range existing {
			addLegacyUser(t, s, fmt.Sprintf("user%d", i))
		}

		if _, err := s.CreateFirstAccount(ctx, "maria", "hash", "token", t0, at(1)); !errors.Is(err, auth.ErrSetupClosed) {
			t.Errorf("%d users: err = %v, want ErrSetupClosed", existing, err)
		}
		if users, sessions := countRows(t, s, "users"), countRows(t, s, "sessions"); users != existing || sessions != 0 {
			t.Errorf("%d users: got %d users and %d sessions", existing, users, sessions)
		}
		svc := auth.NewService(s)
		if code, err := svc.InitFirstAccess(ctx); err != nil || code != "" {
			t.Errorf("%d users: InitFirstAccess = %q, %v; want no code", existing, code, err)
		}
		for i := range existing {
			if _, _, err := svc.Login(ctx, "", fmt.Sprintf("user%d", i), legacyPassword); err != nil {
				t.Errorf("%d users: user%d cannot sign in: %v", existing, i, err)
			}
		}
	}
}

func TestResetAccountKeepsJobs(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t, filepath.Join(t.TempDir(), "printhub.db"))
	defer s.Close()
	if _, err := s.CreateFirstAccount(ctx, "maria", "hash", "token", t0, at(1)); err != nil {
		t.Fatal(err)
	}
	addLegacyUser(t, s, "ana")
	j := newJob("j1", t0)
	j.CreatedBy = "maria"
	saveJobs(t, s, j)

	users, sessions, err := s.ResetAccount(ctx)
	if err != nil || users != 2 || sessions != 1 {
		t.Errorf("ResetAccount = %d, %d, %v; want 2, 1, nil", users, sessions, err)
	}
	if users, sessions := countRows(t, s, "users"), countRows(t, s, "sessions"); users != 0 || sessions != 0 {
		t.Errorf("left %d users and %d sessions", users, sessions)
	}
	if got, err := s.GetJob(ctx, "j1"); err != nil || got.CreatedBy != "maria" {
		t.Errorf("job = %+v, %v; want it unchanged", got, err)
	}
}
