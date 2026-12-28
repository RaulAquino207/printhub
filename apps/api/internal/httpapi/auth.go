package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
)

const (
	sessionCookie  = "printhub_session"
	maxAuthBytes   = 4 << 10
	csrfHeaderName = "X-Requested-With"
)

// userKey is the context key for the authenticated user. An unexported type
// guarantees no other package can collide with it.
type userKey struct{}

// userFrom returns the user stored in ctx by requireUser.
func userFrom(ctx context.Context) (auth.User, bool) {
	u, ok := ctx.Value(userKey{}).(auth.User)
	return u, ok
}

// requireUser rejects requests without a valid session cookie and stores the
// user in the request context for the handlers.
func (s *server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string
		if c, err := r.Cookie(sessionCookie); err == nil {
			token = c.Value
		}

		user, err := s.auth.Authenticate(r.Context(), token)
		if errors.Is(err, auth.ErrUnauthenticated) {
			writeError(w, http.StatusUnauthorized, "unauthenticated", "sign in to continue")
			return
		}
		if err != nil {
			s.logger.Error("authenticate", "error", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "could not check the session")
			return
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, user)))
	})
}

// checkCSRF protects state-changing requests (ADR 0003). Together with the
// SameSite=Lax cookie:
//   - Origin must be present and allowed, so a page on another site cannot
//     send the request with the user's cookie;
//   - a custom header is required, which browsers only send cross-origin
//     after a CORS preflight that unknown origins fail.
func checkCSRF(allowedOrigins []string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			if r.Header.Get(csrfHeaderName) == "" || !slices.Contains(allowedOrigins, r.Header.Get("Origin")) {
				writeError(w, http.StatusForbidden, "csrf_rejected",
					"state-changing requests need an allowed Origin and the "+csrfHeaderName+" header")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userResponse struct {
	Username string `json:"username"`
}

type sessionResponse struct {
	User userResponse `json:"user"`
}

// decodeAuthBody reads the body as one JSON document of at most maxAuthBytes.
func decodeAuthBody(w http.ResponseWriter, r *http.Request, into any) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxAuthBytes))
	if err != nil {
		return err
	}
	return json.Unmarshal(body, into)
}

// login never logs the username, not even a valid one: it may be the password
// typed in the wrong field, or equal to it.
func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeAuthBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected a JSON body with username and password")
		return
	}

	token, user, err := s.auth.Login(r.Context(), clientHost(r), req.Username, req.Password)
	var tooMany *auth.TooManyAttemptsError
	switch {
	case errors.As(err, &tooMany):
		s.logger.Warn("login refused: too many wrong passwords")
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(tooMany.RetryAfter.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "too many wrong passwords, try again later")
		return
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.logger.Warn("failed login")
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "invalid username or password")
		return
	case err != nil:
		s.logger.Error("login", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not sign in")
		return
	}

	s.logger.Info("login")
	s.writeNewSession(w, http.StatusOK, token, user)
}

// clientHost is the address the request came from, without the port, which
// changes on every connection. Forwarding headers are ignored: anyone can send
// them, so they would let a client escape the login limit.
func clientHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// writeNewSession hands the session token to the browser and answers who signed in.
func (s *server) writeNewSession(w http.ResponseWriter, status int, token string, user auth.User) {
	http.SetCookie(w, s.sessionCookie(token, int(auth.SessionTTL/time.Second)))
	writeJSON(w, status, sessionResponse{User: userResponse{Username: user.Username}})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.auth.Logout(r.Context(), c.Value); err != nil {
			s.logger.Error("logout", "error", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "could not sign out")
			return
		}
	}
	// MaxAge < 0 tells the browser to delete the cookie now.
	http.SetCookie(w, s.sessionCookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	user, _ := userFrom(r.Context())
	writeJSON(w, http.StatusOK, sessionResponse{User: userResponse{Username: user.Username}})
}

// sessionCookie builds the session cookie. No Domain attribute: the cookie
// stays host-only on the API's host, the narrowest scope (ADR 0003).
func (s *server) sessionCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true, // invisible to JavaScript, so XSS cannot steal it
		SameSite: http.SameSiteLaxMode,
		Secure:   s.cookieSecure, // HTTPS only; off for http://localhost
	}
}
