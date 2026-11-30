package ledger

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"time"
)

// LinkCodeTTL is how long a Discord link code stays valid.
const LinkCodeTTL = 10 * time.Minute

// ErrDiscordTaken means the Discord account is already linked to another member.
var ErrDiscordTaken = errors.New("discord account already linked")

// linkAlphabet avoids look-alike characters (no I, L, O, U, 0, 1).
const linkAlphabet = "23456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewDiscordLinkCode returns a one-time code the actor types in Discord as
// /link code:XXXX-XXXX. Asking again replaces any earlier code.
func (s *Service) NewDiscordLinkCode(ctx context.Context, actor Member) (string, time.Time, error) {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = linkAlphabet[int(b[i])%len(linkAlphabet)]
	}
	code := string(b[:4]) + "-" + string(b[4:])
	expires := s.now().UTC().Add(LinkCodeTTL)
	if err := s.store.ReplaceLinkCode(ctx, HashToken(normalizeLinkCode(code)), actor.ID, expires); err != nil {
		return "", time.Time{}, err
	}
	return code, expires, nil
}

// normalizeLinkCode accepts "abcd efgh", "ABCD-EFGH" and "abcdefgh" alike.
func normalizeLinkCode(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(strings.TrimSpace(code)))
}

// LinkDiscord connects discordUserID to the member who created code. The
// code works once. A wrong or expired code returns ErrNotFound.
func (s *Service) LinkDiscord(ctx context.Context, code, discordUserID string) (Member, error) {
	if discordUserID == "" {
		return Member{}, ErrNotFound
	}
	memberID, err := s.store.TakeLinkCode(ctx, HashToken(normalizeLinkCode(code)), s.now().UTC())
	if err != nil {
		return Member{}, err
	}
	if err := s.store.SetDiscordID(ctx, memberID, discordUserID); err != nil {
		return Member{}, err
	}
	m, err := s.store.GetMember(ctx, memberID)
	return m, err
}

// UnlinkDiscord removes the actor's Discord link.
func (s *Service) UnlinkDiscord(ctx context.Context, actor Member) error {
	return s.store.SetDiscordID(ctx, actor.ID, "")
}

// MemberByDiscordID returns the member linked to a Discord user, or
// ErrUnauthorized if nobody is linked.
func (s *Service) MemberByDiscordID(ctx context.Context, discordUserID string) (Member, error) {
	m, err := s.store.MemberByDiscordID(ctx, discordUserID)
	if errors.Is(err, ErrNotFound) {
		return Member{}, ErrUnauthorized
	}
	return m, err
}
