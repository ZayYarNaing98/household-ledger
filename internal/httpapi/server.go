// Package httpapi exposes the ledger as a JSON REST API under /api/v1.
package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
)

// Server holds the API's dependencies.
type Server struct {
	svc *ledger.Service
	log *slog.Logger
}

// New returns the API as an http.Handler.
func New(svc *ledger.Service, log *slog.Logger) http.Handler {
	s := &Server{svc: svc, log: log}
	mux := http.NewServeMux()

	// Go 1.22+ patterns: "METHOD /path/{wildcard}".
	mux.HandleFunc("GET /healthz", s.healthz)

	mux.HandleFunc("GET /api/v1/me", s.authed(s.me))
	mux.HandleFunc("GET /api/v1/categories", s.authed(s.listCategories))
	mux.HandleFunc("POST /api/v1/categories", s.authed(s.createCategory))

	mux.HandleFunc("GET /api/v1/transactions", s.authed(s.listTransactions))
	mux.HandleFunc("POST /api/v1/transactions", s.authed(s.createTransaction))
	mux.HandleFunc("GET /api/v1/transactions/{id}", s.authed(s.getTransaction))
	mux.HandleFunc("PATCH /api/v1/transactions/{id}", s.authed(s.updateTransaction))
	mux.HandleFunc("DELETE /api/v1/transactions/{id}", s.authed(s.deleteTransaction))
	mux.HandleFunc("POST /api/v1/transactions/{id}/restore", s.authed(s.restoreTransaction))
	mux.HandleFunc("POST /api/v1/undo", s.authed(s.undo))

	mux.HandleFunc("GET /api/v1/summary", s.authed(s.summary))
	mux.HandleFunc("GET /api/v1/summary/categories", s.authed(s.categoryTotals))

	// Unknown /api paths get a JSON 404 rather than the mux's plain text.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})

	return s.recoverer(s.logRequests(mux))
}
