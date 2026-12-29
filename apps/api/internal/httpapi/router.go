// Package httpapi exposes PrintHub over HTTP: routing, middleware and handlers.
package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/RaulAquino207/printhub/apps/api/internal/auth"
	"github.com/RaulAquino207/printhub/apps/api/internal/document"
	"github.com/RaulAquino207/printhub/apps/api/internal/job"
	"github.com/RaulAquino207/printhub/apps/api/internal/printer"
	"github.com/RaulAquino207/printhub/apps/api/internal/store"
	"github.com/RaulAquino207/printhub/apps/api/internal/worker"
)

// Dependencies are everything the HTTP layer needs, passed explicitly by main.
type Dependencies struct {
	Logger *slog.Logger
	// CORSOrigins lists the browser origins allowed to call the API
	// cross-origin (e.g. the web app).
	CORSOrigins []string
	Printers    *printer.Registry
	Store       *store.Store
	Jobs        *job.Service
	Documents   *document.Storage
	Worker      *worker.Worker
	Auth        *auth.Service
	// CookieSecure marks the session cookie HTTPS-only. Enable it whenever
	// the API is served over HTTPS (always, outside local development).
	CookieSecure bool
}

// server holds the dependencies shared by handlers. Handlers that need them
// are methods on *server.
type server struct {
	logger       *slog.Logger
	printers     *printer.Registry
	store        *store.Store
	jobs         *job.Service
	documents    *document.Storage
	worker       *worker.Worker
	auth         *auth.Service
	cookieSecure bool
}

// NewRouter returns the root HTTP handler of the API.
func NewRouter(deps Dependencies) http.Handler {
	s := &server{
		logger:    deps.Logger,
		printers:  deps.Printers,
		store:     deps.Store,
		jobs:      deps.Jobs,
		documents: deps.Documents,
		worker:    deps.Worker,
		auth:      deps.Auth,

		cookieSecure: deps.CookieSecure,
	}

	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(logRequests(deps.Logger))
	r.Use(middleware.Recoverer)
	r.Use(allowOrigins(deps.CORSOrigins))

	r.Get("/healthz", handleHealth)

	r.Route("/api/v1", func(r chi.Router) {
		r.Use(checkCSRF(deps.CORSOrigins))

		r.Get("/auth/setup", s.setupStatus)
		r.Post("/auth/setup", s.setup)
		r.Post("/auth/login", s.login)

		// Everything else requires a session.
		r.Group(func(r chi.Router) {
			r.Use(s.requireUser)

			r.Post("/auth/logout", s.logout)
			r.Get("/auth/me", s.me)

			r.Get("/print-server", s.getPrintServer)
			r.Put("/print-server", s.setPrintServer)
			r.Post("/print-server/test", s.testPrintServer)
			r.Get("/print-server/queues", s.listQueues)
			r.Get("/printers", s.listPrinters)
			r.Post("/printers", s.createPrinter)
			r.Get("/printers/{id}", s.getPrinter)
			r.Put("/printers/{id}", s.updatePrinter)
			r.Delete("/printers/{id}", s.deletePrinter)
			r.Get("/printers/{id}/photo", s.getPhoto)
			r.Put("/printers/{id}/photo", s.setPhoto)
			r.Delete("/printers/{id}/photo", s.deletePhoto)
			r.Get("/jobs", s.listJobs)
			r.Post("/jobs", s.createJob)
			r.Get("/jobs/{id}", s.getJob)
			r.Post("/jobs/{id}/cancel", s.cancelJob)
		})
	})

	return r
}

// logRequests logs one line per request after it has been handled.
func logRequests(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)

			// Successful reads are mostly the web app polling and would drown
			// everything else, so they are logged at debug level.
			level := slog.LevelInfo
			if r.Method == http.MethodGet && ww.Status() < 400 {
				level = slog.LevelDebug
			}
			logger.Log(r.Context(), level, "request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"duration", time.Since(start),
				"request_id", middleware.GetReqID(r.Context()),
			)
		})
	}
}
