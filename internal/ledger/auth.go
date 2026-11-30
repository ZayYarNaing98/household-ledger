package ledger

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Login rules.
const (
	minPasswordLen = 10
	maxPasswordLen = 128 // caps hashing work per request
	// SessionTTL is how long a login lasts before signing in again.
	SessionTTL     = 30 * 24 * time.Hour
	sessionPrefix  = "hls_"
	minUsernameLen = 3
	maxUsernameLen = 32
)

var usernameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// NormalizeUsername lower-cases and trims a username so "Alex " and "alex"
// are the same account.
func NormalizeUsername(u string) string { return strings.ToLower(strings.TrimSpace(u)) }

// CheckUsername validates a normalized username.
func CheckUsername(u string) error {
	if n := utf8.RuneCountInString(u); n < minUsernameLen || n > maxUsernameLen {
		return invalid("username", "must be %d to %d characters", minUsernameLen, maxUsernameLen)
	}
	if !usernameRE.MatchString(u) {
		return invalid("username", "may use only a-z, 0-9, dot, dash and underscore, and must start with a letter or digit")
	}
	return nil
}

// CheckNewPassword validates a password someone is choosing.
func CheckNewPassword(p string) error { return checkPassword("password", p) }

func checkPassword(field, p string) error {
	n := utf8.RuneCountInString(p)
	if n < minPasswordLen {
		return invalid(field, "must be at least %d characters", minPasswordLen)
	}
	if n > maxPasswordLen {
		return invalid(field, "must be at most %d characters", maxPasswordLen)
	}
	return nil
}

// SetCredentials gives a member a username and password (or replaces them)
// and signs them out everywhere. It is an operator action (CLI).
func (s *Service) SetCredentials(ctx context.Context, memberID, username, password string) (Member, error) {
	m, err := s.store.GetMember(ctx, memberID)
	if err != nil {
		return Member{}, err
	}
	username = NormalizeUsername(username)
	if err := CheckUsername(username); err != nil {
		return Member{}, err
	}
	if err := CheckNewPassword(password); err != nil {
		return Member{}, err
	}
	if err := s.store.SetCredentials(ctx, m.ID, username, HashPassword(password)); err != nil {
		if errors.Is(err, ErrUsernameTaken) {
			return Member{}, invalid("username", "%q is already taken", username)
		}
		return Member{}, err
	}
	if err := s.store.DeleteMemberSessions(ctx, m.ID); err != nil {
		return Member{}, err
	}
	m.Username = username
	return m, nil
}

// MemberByUsername finds the member who signs in with username.
func (s *Service) MemberByUsername(ctx context.Context, username string) (Member, error) {
	m, _, err := s.store.MemberByUsername(ctx, NormalizeUsername(username))
	return m, err
}

// Session is a successful login: give Token to the browser as a cookie.
type Session struct {
	Member    Member
	Token     string
	ExpiresAt time.Time
}

// Login checks a username and password and starts a session. Every failure
// is ErrUnauthorized, so callers cannot tell a wrong password from an
// unknown username.
func (s *Service) Login(ctx context.Context, username, password string) (Session, error) {
	username = NormalizeUsername(username)
	if username == "" || password == "" || utf8.RuneCountInString(password) > maxPasswordLen {
		return Session{}, ErrUnauthorized
	}
	m, hash, err := s.store.MemberByUsername(ctx, username)
	switch {
	case errors.Is(err, ErrNotFound):
		_, _ = CheckPassword(password, dummyHash()) // same work as a real check
		return Session{}, ErrUnauthorized
	case err != nil:
		return Session{}, err
	}
	ok, err := CheckPassword(password, hash)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, ErrUnauthorized
	}
	// Tidy up old sessions now and then; logins are rare, so this is cheap.
	if err := s.store.DeleteExpiredSessions(ctx, s.now().UTC()); err != nil {
		return Session{}, err
	}
	return s.newSession(ctx, m)
}

func (s *Service) newSession(ctx context.Context, m Member) (Session, error) {
	now := s.now().UTC()
	token := sessionPrefix + strings.TrimPrefix(NewToken(), tokenPrefix)
	expires := now.Add(SessionTTL)
	if err := s.store.CreateSession(ctx, HashToken(token), m.ID, now, expires); err != nil {
		return Session{}, err
	}
	return Session{Member: m, Token: token, ExpiresAt: expires}, nil
}

// AuthenticateSession returns the member owning a live session token.
func (s *Service) AuthenticateSession(ctx context.Context, token string) (Member, error) {
	if !strings.HasPrefix(token, sessionPrefix) {
		return Member{}, ErrUnauthorized
	}
	m, err := s.store.MemberBySession(ctx, HashToken(token), s.now().UTC())
	if errors.Is(err, ErrNotFound) {
		return Member{}, ErrUnauthorized
	}
	return m, err
}

// Logout ends one session. Ending a session that does not exist is not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	if !strings.HasPrefix(token, sessionPrefix) {
		return nil
	}
	return s.store.DeleteSession(ctx, HashToken(token))
}

// ChangePassword replaces the actor's password after checking the current
// one, ends all their sessions, and returns a fresh session for this device.
func (s *Service) ChangePassword(ctx context.Context, actor Member, current, next string) (Session, error) {
	if actor.Username == "" {
		return Session{}, invalid("password", "this member has no password login; ask an admin to run hlctl set-password")
	}
	_, hash, err := s.store.MemberByUsername(ctx, actor.Username)
	if err != nil {
		return Session{}, err
	}
	ok, err := CheckPassword(current, hash)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, invalid("current_password", "is not correct")
	}
	if err := checkPassword("new_password", next); err != nil {
		return Session{}, err
	}
	if err := s.store.SetCredentials(ctx, actor.ID, actor.Username, HashPassword(next)); err != nil {
		return Session{}, err
	}
	if err := s.store.DeleteMemberSessions(ctx, actor.ID); err != nil {
		return Session{}, err
	}
	return s.newSession(ctx, actor)
}
