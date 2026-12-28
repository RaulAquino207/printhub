package auth_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
)

func initFirstAccess(t *testing.T, s *auth.Service) string {
	t.Helper()
	code, err := s.InitFirstAccess(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func assertOpen(t *testing.T, s *auth.Service, want bool) {
	t.Helper()
	if open, err := s.FirstAccessOpen(context.Background()); err != nil || open != want {
		t.Errorf("FirstAccessOpen = %v, %v; want %v", open, err, want)
	}
}

func TestFirstAccessWorksOnce(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	assertOpen(t, s, false) // until the API has started
	code := initFirstAccess(t, s)
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(code) {
		t.Errorf("setup code %q is not 32 hex characters", code)
	}
	assertOpen(t, s, true)

	token, user, err := s.CreateFirstAccount(ctx, " "+code+"\n", "maria", "correct horse")
	if err != nil || user.Username != "maria" {
		t.Fatalf("CreateFirstAccount = %+v, %v", user, err)
	}
	if got, err := s.Authenticate(ctx, token); err != nil || got != user {
		t.Errorf("Authenticate = %+v, %v; want %+v signed in", got, err, user)
	}
	assertOpen(t, s, false)
	if _, _, err := s.CreateFirstAccount(ctx, code, "ana", "correct horse"); !errors.Is(err, auth.ErrSetupClosed) {
		t.Errorf("second account err = %v, want ErrSetupClosed", err)
	}
	if code := initFirstAccess(t, s); code != "" {
		t.Error("first access opened again with an account")
	}
}

// Whoever does not have the code learns nothing, and mistakes do not spend it.
func TestFirstAccessRefusals(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	code := initFirstAccess(t, s)

	for _, bad := range []string{"", code[:31], code + "0", strings.ToUpper(code) + "x", strings.Repeat("0", 32)} {
		if _, _, err := s.CreateFirstAccount(ctx, bad, "", ""); !errors.Is(err, auth.ErrInvalidSetupCode) {
			t.Errorf("code %q: err = %v, want ErrInvalidSetupCode before any other check", bad, err)
		}
	}
	var invalid *auth.ValidationError
	if _, _, err := s.CreateFirstAccount(ctx, code, "Maria", ""); !errors.As(err, &invalid) || len(invalid.Fields) != 2 {
		t.Errorf("invalid fields err = %v, want both fields", err)
	}
	assertOpen(t, s, true)
	if _, _, err := s.CreateFirstAccount(ctx, code, "maria", "correct horse"); err != nil {
		t.Errorf("the code stopped working: %v", err)
	}
}

// The API that was running during a reset must not accept its old code.
func TestResetNeedsARestart(t *testing.T) {
	ctx := context.Background()
	s, st := newService(t)
	code := initFirstAccess(t, s)
	if _, _, err := s.CreateFirstAccount(ctx, code, "maria", "correct horse"); err != nil {
		t.Fatal(err)
	}
	startedWithAccount := auth.NewService(st)
	initFirstAccess(t, startedWithAccount)

	if _, _, err := st.ResetAccount(ctx); err != nil {
		t.Fatal(err)
	}
	for _, running := range []*auth.Service{s, startedWithAccount} {
		assertOpen(t, running, false)
		if _, _, err := running.CreateFirstAccount(ctx, code, "ana", "correct horse"); !errors.Is(err, auth.ErrSetupClosed) {
			t.Errorf("err = %v, want ErrSetupClosed until a restart", err)
		}
	}

	restarted := auth.NewService(st)
	if newCode := initFirstAccess(t, restarted); newCode == "" || newCode == code {
		t.Errorf("code after the restart = %q, want a new one", newCode)
	}
	assertOpen(t, restarted, true)
}

// With nothing to delete, the running API and its unused code still work.
func TestResetBeforeTheFirstAccountKeepsTheCode(t *testing.T) {
	ctx := context.Background()
	s, st := newService(t)
	code := initFirstAccess(t, s)

	if users, sessions, err := st.ResetAccount(ctx); err != nil || users != 0 || sessions != 0 {
		t.Fatalf("ResetAccount = %d, %d, %v; want 0, 0, nil", users, sessions, err)
	}
	assertOpen(t, s, true)
	if _, _, err := s.CreateFirstAccount(ctx, code, "maria", "correct horse"); err != nil {
		t.Errorf("CreateFirstAccount after the reset: %v", err)
	}
}

func TestValidateCredentials(t *testing.T) {
	const allowed = "abcdefghijklmnopqrstuvwxyz0123456789._-"
	refused := []string{"A", " ", "@", "/", "é", "\n", "\x00"}
	chars := []string{"a", "Z", " ", "é", "🖨"} // 1 to 4 bytes
	rng := rand.New(rand.NewPCG(20261228, 1))

	for range 2000 {
		var username strings.Builder
		length := rng.IntN(36)
		for range length {
			username.WriteByte(allowed[rng.IntN(len(allowed))])
		}
		name := username.String()
		wantUsername := ""
		switch {
		case length == 0:
			wantUsername = auth.ReasonRequired
		case length < 3 || length > 32:
			wantUsername = auth.ReasonInvalidFormat
		case rng.IntN(3) == 0: // one refused character anywhere, same length
			i := rng.IntN(length)
			name = name[:i] + refused[rng.IntN(len(refused))] + name[i+1:]
			wantUsername = auth.ReasonInvalidFormat
		}

		// The limit is in bytes, not in characters.
		var password string
		for size := rng.IntN(80); len(password) < size; {
			password += chars[rng.IntN(len(chars))]
		}
		wantPassword := ""
		switch size := len(password); {
		case size == 0:
			wantPassword = auth.ReasonRequired
		case size < 8:
			wantPassword = auth.ReasonTooShort
		case size > 72:
			wantPassword = auth.ReasonTooLong
		}

		var want []auth.FieldError
		if wantUsername != "" {
			want = append(want, auth.FieldError{Field: "username", Reason: wantUsername})
		}
		if wantPassword != "" {
			want = append(want, auth.FieldError{Field: "password", Reason: wantPassword})
		}
		if got := auth.ValidateCredentials(name, password); !slices.Equal(got, want) {
			t.Fatalf("ValidateCredentials(%q, %q) = %v, want %v", name, password, got, want)
		}
	}
}
