package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
)

const (
	rightLogin = `{"username":"maria","password":"correct horse"}`
	wrongLogin = `{"username":"maria","password":"nope"}`
)

func from(addr string) reqOpt { return func(r *http.Request) { r.RemoteAddr = addr } }

func postLogin(h http.Handler, body string, opts ...reqOpt) *httptest.ResponseRecorder {
	return do(h, http.MethodPost, "/api/v1/auth/login", body, append([]reqOpt{withCSRF}, opts...)...)
}

func TestLoginIsRefusedAfterFiveWrongPasswords(t *testing.T) {
	h := newTestEnv(t).router
	for i := range 5 {
		// A new connection comes from another port.
		if rec := postLogin(h, wrongLogin, from("192.0.2.1:"+strconv.Itoa(1000+i))); rec.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password %d = %d, want 401", i+1, rec.Code)
		}
	}

	rec := postLogin(h, rightLogin, from("192.0.2.1:2000"), withHeader("X-Forwarded-For", "192.0.2.9"))

	if rec.Code != http.StatusTooManyRequests || decodeError(t, rec).Code != "too_many_attempts" {
		t.Fatalf("sixth attempt = %d %s, want 429 too_many_attempts", rec.Code, rec.Body)
	}
	if wait, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || wait < 1 || wait > 60 {
		t.Errorf("Retry-After = %q, want 1 to 60 seconds", rec.Header().Get("Retry-After"))
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); got != "Retry-After" {
		t.Errorf("Access-Control-Expose-Headers = %q, so the web app cannot read Retry-After", got)
	}
	if rec := postLogin(h, rightLogin, from("192.0.2.2:1000")); rec.Code != http.StatusOK {
		t.Errorf("login from another address = %d, want 200", rec.Code)
	}
}

func TestOnlyWrongPasswordsCountForTheLoginLimit(t *testing.T) {
	env := newTestEnv(t)
	for range 6 {
		if rec := postLogin(env.router, rightLogin); rec.Code != http.StatusOK {
			t.Fatalf("right password = %d, want 200", rec.Code)
		}
		if rec := postLogin(env.router, `{"username":`); rec.Code != http.StatusBadRequest {
			t.Fatalf("malformed body = %d, want 400", rec.Code)
		}
		if rec := do(env.router, http.MethodPost, "/api/v1/auth/login", wrongLogin); rec.Code != http.StatusForbidden {
			t.Fatalf("no CSRF header = %d, want 403", rec.Code)
		}
	}

	env.store.Close()
	for range 6 {
		if rec := postLogin(env.router, rightLogin); rec.Code != http.StatusInternalServerError {
			t.Fatalf("login without a database = %d, want 500", rec.Code)
		}
	}
}

func TestSimultaneousWrongPasswordsCannotPassTheLoginLimit(t *testing.T) {
	h := newTestEnv(t).router
	var checked atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if postLogin(h, wrongLogin).Code == http.StatusUnauthorized {
				checked.Add(1)
			}
		})
	}
	wg.Wait()
	if got := checked.Load(); got != 5 {
		t.Errorf("%d passwords checked, want 5", got)
	}
}
