package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
)

type setupStatusResponse struct {
	Open bool `json:"open"`
}

type setupRequest struct {
	Code     string `json:"code"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// setupStatus says whether the first account can still be created, so the web
// app knows which screen to show.
func (s *server) setupStatus(w http.ResponseWriter, r *http.Request) {
	open, err := s.auth.FirstAccessOpen(r.Context())
	if err != nil {
		s.logger.Error("check first access", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not check first access")
		return
	}
	writeJSON(w, http.StatusOK, setupStatusResponse{Open: open})
}

// setup creates the first account and signs it in.
func (s *server) setup(w http.ResponseWriter, r *http.Request) {
	var req setupRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxAuthBytes)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "expected a JSON body with code, username and password")
		return
	}

	token, user, err := s.auth.CreateFirstAccount(r.Context(), req.Code, req.Username, req.Password)
	var invalid *auth.ValidationError
	switch {
	case errors.Is(err, auth.ErrSetupClosed):
		writeError(w, http.StatusConflict, "setup_closed", "the first account was already created")
		return
	case errors.Is(err, auth.ErrInvalidSetupCode):
		s.logger.Warn("first access refused: wrong setup code")
		writeError(w, http.StatusForbidden, "invalid_setup_code", "the setup code is not the one in the API log")
		return
	case errors.As(err, &invalid):
		fields := make([]fieldError, len(invalid.Fields))
		for i, f := range invalid.Fields {
			fields[i] = fieldError(f)
		}
		writeValidationError(w, fields)
		return
	case err != nil:
		s.logger.Error("create first account", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "could not create the account")
		return
	}

	s.logger.Info("first account created", "username", user.Username)
	s.writeNewSession(w, http.StatusCreated, token, user)
}
