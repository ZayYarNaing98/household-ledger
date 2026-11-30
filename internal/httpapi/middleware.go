package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
)

// authedHandler is a handler that runs for a signed-in member.
type authedHandler func(w http.ResponseWriter, r *http.Request, actor ledger.Member)

// authed identifies the caller and passes the member to next. It accepts
// either "Authorization: Bearer <API token>" (scripts, curl) or the session
// cookie set at login (the browser UI). The member's household is the only
// one next can touch.
func (s *Server) authed(next authedHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var (
			actor ledger.Member
			err   = ledger.ErrUnauthorized
		)
		if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			actor, err = s.svc.Authenticate(r.Context(), strings.TrimSpace(token))
		} else if c, cerr := r.Cookie(sessionCookie); cerr == nil {
			actor, err = s.svc.AuthenticateSession(r.Context(), c.Value)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		next(w, r, actor)
	}
}

// statusRecorder remembers the status code for logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		s.log.InfoContext(r.Context(), "request",
			"method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

// recoverer turns a panic in a handler into a 500 instead of a dropped connection.
func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				s.log.ErrorContext(r.Context(), "panic", "value", v, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "internal", "something went wrong")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
