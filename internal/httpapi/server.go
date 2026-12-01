// Package httpapi exposes the ledger as a JSON REST API under /api/v1 and
// serves the browser UI.
package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
)

// Options configures the HTTP layer.
type Options struct {
	// UI is the browser app's files, served at "/". Nil serves no UI.
	UI fs.FS
	// ClientIPHeader names a header holding the visitor's IP when behind a
	// proxy, e.g. "CF-Connecting-IP" for Cloudflare. Empty uses the TCP peer.
	ClientIPHeader string
	// Discord, if not nil, handles POST /webhooks/discord.
	Discord http.Handler
}

// Server holds the API's dependencies.
type Server struct {
	svc  *ledger.Service
	log  *slog.Logger
	opts Options

	// Failed sign-ins are limited per IP and per username.
	loginByIP   *failureLimiter
	loginByUser *failureLimiter
}

// New returns the API and UI as one http.Handler.
func New(svc *ledger.Service, log *slog.Logger, opts Options) http.Handler {
	s := &Server{
		svc: svc, log: log, opts: opts,
		loginByIP:   newFailureLimiter(20, 15*time.Minute),
		loginByUser: newFailureLimiter(5, 15*time.Minute),
	}
	mux := http.NewServeMux()

	// Go 1.22+ patterns: "METHOD /path/{wildcard}".
	mux.HandleFunc("GET /healthz", s.healthz)

	mux.HandleFunc("POST /api/v1/login", s.login)
	mux.HandleFunc("POST /api/v1/logout", s.logout)
	mux.HandleFunc("POST /api/v1/password", s.authed(s.changePassword))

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

	mux.HandleFunc("POST /api/v1/discord/link-code", s.authed(s.discordLinkCode))
	mux.HandleFunc("DELETE /api/v1/discord/link", s.authed(s.discordUnlink))
	if opts.Discord != nil {
		// Discord's servers call this; it checks Discord's signature itself.
		mux.Handle("POST /webhooks/discord", opts.Discord)
	}

	// Unknown /api paths get a JSON 404 rather than the mux's plain text.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such endpoint")
	})

	if opts.UI != nil {
		mux.Handle("/", static(opts.UI))
	}

	// The session cookie is sent automatically by browsers, so another site
	// could try to make a visitor's browser POST here (CSRF). Go's
	// CrossOriginProtection rejects cross-site POST/PATCH/DELETE using the
	// browser's Sec-Fetch-Site and Origin headers. Tools like curl send
	// neither and are unaffected.
	csrf := http.NewCrossOriginProtection()

	return s.recoverer(s.logRequests(csrf.Handler(mux)))
}
