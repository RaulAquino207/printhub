package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
)

const setupPath = "/api/v1/auth/setup"

// emptyAPI is an API that just started without any account.
type emptyAPI struct {
	router http.Handler
	store  *store.Store
	code   string
	logs   *bytes.Buffer // at any level
}

func newEmptyAPI(t *testing.T) emptyAPI {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "printhub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	sessions := auth.NewService(st)
	code, err := sessions.InitFirstAccess(ctx)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	h := NewRouter(Dependencies{
		Logger:      slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
		CORSOrigins: []string{testOrigin},
		Auth:        sessions,
	})
	return emptyAPI{router: h, store: st, code: code, logs: logs}
}

func setupBody(code, username, password string) string {
	return fmt.Sprintf(`{"code":%q,"username":%q,"password":%q}`, code, username, password)
}

func assertSetupOpen(t *testing.T, h http.Handler, want bool) {
	t.Helper()
	rec := do(h, http.MethodGet, setupPath, "")
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != fmt.Sprintf(`{"open":%v}`, want) {
		t.Errorf("GET %s = %d %s, want open=%v", setupPath, rec.Code, got, want)
	}
}

func TestSetupCreatesTheAccountAndSignsIn(t *testing.T) {
	api := newEmptyAPI(t)
	h, code := api.router, api.code
	assertSetupOpen(t, h, true)

	rec := do(h, http.MethodPost, setupPath, setupBody(code, testUsername, testPassword), withCSRF)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d; body: %s", rec.Code, rec.Body)
	}
	var body sessionResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil || body.User.Username != testUsername {
		t.Errorf("body = %+v, %v", body, err)
	}
	login := do(h, http.MethodPost, "/api/v1/auth/login", `{"username":"maria","password":"correct horse"}`, withCSRF)
	cookies, loginCookies := rec.Result().Cookies(), login.Result().Cookies()
	if len(cookies) != 1 || len(loginCookies) != 1 {
		t.Fatalf("cookies: setup %v, login %v; want one each", cookies, loginCookies)
	}
	if me := do(h, http.MethodGet, "/api/v1/auth/me", "", withCookie(cookies[0].Value)); me.Code != http.StatusOK {
		t.Errorf("GET /auth/me with the new cookie = %d, want 200", me.Code)
	}
	cookies[0].Value, loginCookies[0].Value = "", ""
	if got, want := cookies[0].String(), loginCookies[0].String(); got != want {
		t.Errorf("setup cookie %q differs from the login cookie %q", got, want)
	}
	assertSetupOpen(t, h, false)
}

func TestSetupRefusals(t *testing.T) {
	api := newEmptyAPI(t)
	h, code := api.router, api.code
	valid := setupBody(code, testUsername, testPassword)

	tests := []struct {
		name     string
		body     string
		opts     []reqOpt
		wantCode int
		wantErr  string
	}{
		{"no CSRF header", valid, []reqOpt{withOrigin(testOrigin)}, 403, "csrf_rejected"},
		{"foreign origin", valid, []reqOpt{withOrigin("http://evil.example"), withHeader(csrfHeaderName, "x")}, 403, "csrf_rejected"},
		{"no origin", valid, []reqOpt{withHeader(csrfHeaderName, "x")}, 403, "csrf_rejected"},
		{"malformed body", `{"code":`, []reqOpt{withCSRF}, 400, "invalid_request"},
		{"body too large", setupBody(code, testUsername, strings.Repeat("x", maxBodyBytes)), []reqOpt{withCSRF}, 400, "invalid_request"},
		{"trailing data", valid + strings.Repeat("x", 10), []reqOpt{withCSRF}, 400, "invalid_request"},
		{"trailing data over the limit", valid + strings.Repeat(" ", maxBodyBytes), []reqOpt{withCSRF}, 400, "invalid_request"},
		{"wrong code with invalid fields", setupBody("wrong", "", ""), []reqOpt{withCSRF}, 403, "invalid_setup_code"},
		{"invalid fields", setupBody(code, "", "short"), []reqOpt{withCSRF}, 422, "validation_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(h, http.MethodPost, setupPath, tt.body, tt.opts...)
			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d; body: %s", rec.Code, tt.wantCode, rec.Body)
			}
			got := decodeError(t, rec)
			if got.Code != tt.wantErr {
				t.Errorf("code = %q, want %q", got.Code, tt.wantErr)
			}
			if want := "[{username required} {password too_short}]"; tt.wantCode == 422 && fmt.Sprint(got.Fields) != want {
				t.Errorf("fields = %v, want %s", got.Fields, want)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Error("a cookie was set on a refused request")
			}
			assertSetupOpen(t, h, true)
		})
	}
}

func TestSetupIsClosedWithAnAccount(t *testing.T) {
	h := newTestEnv(t).router

	assertSetupOpen(t, h, false)
	rec := do(h, http.MethodPost, setupPath, setupBody("", "ana", testPassword), withCSRF)
	if rec.Code != http.StatusConflict || decodeError(t, rec).Code != "setup_closed" {
		t.Errorf("POST %s = %d, want 409 setup_closed", setupPath, rec.Code)
	}
}

func TestConcurrentSetupsCreateOneAccount(t *testing.T) {
	api := newEmptyAPI(t)
	h, code := api.router, api.code
	const requests = 20
	responses := make([]*httptest.ResponseRecorder, requests)
	var wg sync.WaitGroup
	for i := range requests {
		wg.Go(func() {
			body := setupBody(code, fmt.Sprintf("user%d", i), testPassword)
			responses[i] = do(h, http.MethodPost, setupPath, body, withCSRF)
		})
	}
	wg.Wait()

	count := map[int]int{}
	for i, rec := range responses {
		count[rec.Code]++
		cookies := rec.Result().Cookies()
		if rec.Code != http.StatusCreated {
			if len(cookies) != 0 {
				t.Errorf("a cookie was set with status %d", rec.Code)
			}
			continue
		}
		if len(cookies) != 1 {
			t.Fatalf("the winner got cookies %v, want one", cookies)
		}
		me := do(h, http.MethodGet, "/api/v1/auth/me", "", withCookie(cookies[0].Value))
		if want := fmt.Sprintf(`"user%d"`, i); me.Code != http.StatusOK || !strings.Contains(me.Body.String(), want) {
			t.Errorf("GET /auth/me as the winner = %d %s, want %s", me.Code, me.Body, want)
		}
	}
	if count[http.StatusCreated] != 1 || count[http.StatusConflict] != requests-1 {
		t.Errorf("statuses = %v, want one 201 and the rest 409", count)
	}
	// The reset reports what was in the database.
	if users, sessions, err := api.store.ResetAccount(context.Background()); err != nil || users != 1 || sessions != 1 {
		t.Errorf("saved %d users and %d sessions, %v; want one of each", users, sessions, err)
	}
}

func TestAuthNeverLogsWhatWasTyped(t *testing.T) {
	api := newEmptyAPI(t)
	h, code, logs := api.router, api.code, api.logs
	const secret = "typed-secret"
	post := func(path, body string, want int) {
		t.Helper()
		if rec := do(h, http.MethodPost, path, body, withCSRF); rec.Code != want {
			t.Fatalf("POST %s = %d, want %d", path, rec.Code, want)
		}
	}

	post(setupPath, setupBody(secret, secret, secret), 403)
	post(setupPath, setupBody(code, secret+"!", secret), 422)
	post(setupPath, setupBody(code, secret, secret), 201) // username equal to the password
	post(setupPath, setupBody(code, secret, secret), 409)
	post("/api/v1/auth/login", fmt.Sprintf(`{"username":%q,"password":%q}`, secret, secret), 200)
	post("/api/v1/auth/login", fmt.Sprintf(`{"username":%q,"password":"maria"}`, secret), 401)

	for _, private := range []string{secret, code, "$2a$"} {
		if strings.Contains(logs.String(), private) {
			t.Errorf("the log has %q:\n%s", private, logs)
		}
	}
	for _, event := range []string{"first account created", "msg=login", "failed login"} {
		if !strings.Contains(logs.String(), event) {
			t.Errorf("the log does not have %q", event)
		}
	}
}
