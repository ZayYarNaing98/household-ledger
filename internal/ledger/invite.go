package ledger

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
)

// InviteTTL is how long an invite code stays valid.
const InviteTTL = 7 * 24 * time.Hour

// NewInvite returns a one-time code like "ABCD-EFGH-JKLM" that lets one person
// join the actor's household. It replaces the household's earlier code. Only
// admins may invite.
func (s *Service) NewInvite(ctx context.Context, actor Member) (string, time.Time, error) {
	if !actor.IsAdmin() {
		return "", time.Time{}, ErrForbidden
	}
	c := rand.Text()[:12] // base32, so 60 random bits
	expires := s.now().UTC().Add(InviteTTL)
	if err := s.store.SetInvite(ctx, actor.HouseholdID, HashToken(c), expires); err != nil {
		return "", time.Time{}, err
	}
	return c[:4] + "-" + c[4:8] + "-" + c[8:], expires, nil
}

// JoinRequest is the input to Join.
type JoinRequest struct {
	InviteCode string `json:"invite_code"`
	Name       string `json:"name"`
	Username   string `json:"username"`
	Password   string `json:"password"`
}

// Join creates an account in the household that made the invite code, as an
// ordinary member, and signs them in. The code is used up only if that works.
func (s *Service) Join(ctx context.Context, in JoinRequest) (Session, error) {
	m, hash, err := s.newMember("", in.Name, RoleMember, in.Username, in.Password)
	if err != nil {
		return Session{}, err
	}
	m, err = s.store.JoinHousehold(ctx, HashToken(normalizeInvite(in.InviteCode)), s.now().UTC(), m, hash)
	if errors.Is(err, ErrNotFound) {
		return Session{}, invalid("invite_code", "is wrong, already used or expired")
	}
	if err != nil {
		return Session{}, usernameError(err, m.Username)
	}
	return s.newSession(ctx, m)
}

// normalizeInvite accepts "abcd efgh jklm" and "ABCDEFGHJKLM" alike.
func normalizeInvite(code string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
}
