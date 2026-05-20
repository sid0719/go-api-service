// Package api wires together the HTTP router, handlers, and middleware.
//
// All routes are registered on a single http.ServeMux using the Go 1.22
// method+pattern syntax (e.g. "POST /request").  Path parameters are
// extracted with r.PathValue.
package api

import (
	"net/http"
	"time"

	"backend-assignment/internal/catalog"
	"backend-assignment/internal/ratelimit"
)

// Server owns the limiter, product store, and the HTTP mux.
type Server struct {
	limiter *ratelimit.Limiter
	store   *catalog.Store
	mux     *http.ServeMux
}

// New constructs and wires the server.
func New(limiter *ratelimit.Limiter, store *catalog.Store) *Server {
	s := &Server{
		limiter: limiter,
		store:   store,
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	// Part 1 — rate-limited request ingestion
	s.mux.HandleFunc("POST /request", s.handleRequest)
	s.mux.HandleFunc("GET /stats", s.handleStats)

	// Part 2 — product catalog
	s.mux.HandleFunc("POST /products", s.handleCreateProduct)
	s.mux.HandleFunc("GET /products", s.handleListProducts)
	s.mux.HandleFunc("GET /products/{id}", s.handleGetProduct)
	s.mux.HandleFunc("POST /products/{id}/media", s.handleAddMedia)

	// Operational endpoint
	s.mux.HandleFunc("GET /health", s.handleHealth)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, envelope{
		"status": "ok",
		"time":   time.Now().UTC().Format(time.RFC3339),
	})
}
