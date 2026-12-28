package auth_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
)

// These tests use the real SQLite store, so they also cover the queries.
// They live in package auth_test because store imports auth.

func newService(t *testing.T) (*auth.Service, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "printhub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return auth.NewService(st), st
}

func TestLoginAndSessions(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	code, err := s.InitFirstAccess(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.CreateFirstAccount(ctx, code, "maria", "correct horse"); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.Login(ctx, "192.0.2.1", "maria", "wrong password"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("wrong password err = %v, want ErrInvalidCredentials", err)
	}
	if _, _, err := s.Login(ctx, "192.0.2.1", "nobody", "correct horse"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("unknown user err = %v, want ErrInvalidCredentials", err)
	}

	token, user, err := s.Login(ctx, "192.0.2.1", "maria", "correct horse")
	if err != nil || token == "" || user.Username != "maria" {
		t.Fatalf("Login = %q, %+v, %v", token, user, err)
	}

	got, err := s.Authenticate(ctx, token)
	if err != nil || got.Username != "maria" {
		t.Fatalf("Authenticate = %+v, %v", got, err)
	}

	for _, bad := range []string{"", "not-a-token", token + "x"} {
		if _, err := s.Authenticate(ctx, bad); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("Authenticate(%q) err = %v, want ErrUnauthenticated", bad, err)
		}
	}

	if err := s.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("after logout err = %v, want ErrUnauthenticated", err)
	}
}
