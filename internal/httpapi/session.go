package httpapi

import (
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
)

// sessionCookie holds the session token. HttpOnly keeps it away from page
// JavaScript, so a script injected into the page could not steal it.
const sessionCookie = "hl_session"

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, sess ledger.Session) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    sess.Token,
		Path:     "/",
		Expires:  sess.ExpiresAt,
		MaxAge:   int(time.Until(sess.ExpiresAt).Seconds()),
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
}

// isHTTPS is true for direct TLS and behind a proxy that terminates TLS
// (the proxy must set X-Forwarded-Proto: https). On plain
// http://localhost the cookie is sent without Secure so local dev works.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// clientIP returns the caller's IP for rate limiting. Behind a proxy, set
// Options.ClientIPHeader (e.g. "X-Real-IP") so every visitor is not
// counted as the proxy. Only set it when the proxy always overwrites that
// header; otherwise callers could forge it.
func (s *Server) clientIP(r *http.Request) string {
	if s.opts.ClientIPHeader != "" {
		if v := r.Header.Get(s.opts.ClientIPHeader); v != "" {
			return v
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// POST /api/v1/register → creates a household with the caller as its admin
// and signs them in. Open to anyone who can reach the server.
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var in ledger.NewHousehold
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	ip := s.clientIP(r)
	if s.registerByIP.Blocked(ip) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many sign-up attempts; try again in an hour")
		return
	}
	s.registerByIP.Fail(ip)
	sess, err := s.svc.Register(r.Context(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.setSessionCookie(w, r, sess)
	writeJSON(w, http.StatusCreated, map[string]any{"member": sess.Member, "expires_at": sess.ExpiresAt})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// POST /api/v1/login {"username": "...", "password": "..."} → sets the session cookie.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in loginRequest
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	ip := s.clientIP(r)
	user := ledger.NormalizeUsername(in.Username)
	if s.loginByIP.Blocked(ip) || s.loginByUser.Blocked(user) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many failed sign-in attempts; try again in 15 minutes")
		return
	}
	sess, err := s.svc.Login(r.Context(), in.Username, in.Password)
	if errors.Is(err, ledger.ErrUnauthorized) {
		s.loginByIP.Fail(ip)
		s.loginByUser.Fail(user)
		writeError(w, http.StatusUnauthorized, "unauthorized", "wrong username or password")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.loginByUser.Reset(user)
	s.setSessionCookie(w, r, sess)
	writeJSON(w, http.StatusOK, map[string]any{"member": sess.Member, "expires_at": sess.ExpiresAt})
}

// POST /api/v1/logout → ends this browser's session.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.svc.Logout(r.Context(), c.Value); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	clearSessionCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

type passwordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

// POST /api/v1/password → changes the caller's password and signs out their
// other devices. This browser gets a fresh session cookie.
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, actor ledger.Member) {
	var in passwordRequest
	if err := decode(w, r, &in); err != nil {
		s.fail(w, r, err)
		return
	}
	sess, err := s.svc.ChangePassword(r.Context(), actor, in.CurrentPassword, in.NewPassword)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := r.Cookie(sessionCookie); err == nil {
		s.setSessionCookie(w, r, sess)
	}
	w.WriteHeader(http.StatusNoContent)
}
