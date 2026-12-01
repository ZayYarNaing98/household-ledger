package ledger

import (
	"context"
	"time"
)

// Store is everything the Service needs from persistence.
//
// The interface is defined here, by its consumer, so the ledger package does
// not depend on any database. internal/store implements it on top of SQLite
// and Cloudflare D1.
//
// Every household-owned lookup takes householdID and must filter on it:
// that filter is what keeps families' data apart. Lookups return ErrNotFound
// when nothing matches.
type Store interface {
	CreateHousehold(ctx context.Context, h Household) error
	GetHousehold(ctx context.Context, id string) (Household, error)

	// CreateMember stores m with the SHA-256 hash of its API token
	// (empty for members who only use chat).
	CreateMember(ctx context.Context, m Member, tokenHash string) error
	MemberByTokenHash(ctx context.Context, tokenHash string) (Member, error)
	MemberByDiscordID(ctx context.Context, discordID string) (Member, error)
	GetMember(ctx context.Context, id string) (Member, error)
	// MemberByUsername returns the member and their password hash.
	MemberByUsername(ctx context.Context, username string) (Member, string, error)
	// SetCredentials sets a member's username and password hash. It returns
	// ErrUsernameTaken if another member already has the username.
	SetCredentials(ctx context.Context, memberID, username, passwordHash string) error
	ListMembers(ctx context.Context, householdID string) ([]Member, error)
	// SetDiscordID links (or with "" unlinks) a Discord account. It returns
	// ErrDiscordTaken if another member already has that Discord account.
	SetDiscordID(ctx context.Context, memberID, discordID string) error

	// ReplaceLinkCode stores a member's Discord link code, dropping older ones.
	ReplaceLinkCode(ctx context.Context, codeHash, memberID string, expires time.Time) error
	// TakeLinkCode returns the member for an unexpired code and deletes it,
	// or ErrNotFound.
	TakeLinkCode(ctx context.Context, codeHash string, now time.Time) (memberID string, err error)

	// Sessions are stored by the SHA-256 of their token.
	CreateSession(ctx context.Context, tokenHash, memberID string, created, expires time.Time) error
	// MemberBySession returns the member owning a session that has not expired at now.
	MemberBySession(ctx context.Context, tokenHash string, now time.Time) (Member, error)
	DeleteSession(ctx context.Context, tokenHash string) error
	DeleteMemberSessions(ctx context.Context, memberID string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error

	CreateCategory(ctx context.Context, c Category) error
	GetCategory(ctx context.Context, householdID, id string) (Category, error)
	ListCategories(ctx context.Context, householdID string) ([]Category, error)

	CreateTransaction(ctx context.Context, t Transaction) error
	// GetTransaction returns the transaction even if it is soft-deleted.
	GetTransaction(ctx context.Context, householdID, id string) (Transaction, error)
	UpdateTransaction(ctx context.Context, t Transaction) error
	// SetTransactionDeleted soft-deletes (at != nil) or restores (at == nil).
	SetTransactionDeleted(ctx context.Context, householdID, id string, at *time.Time) error
	// ListTransactions returns non-deleted transactions, newest first.
	ListTransactions(ctx context.Context, householdID string, f Filter) ([]Transaction, error)

	// Totals sums non-deleted income and expense between from and to (inclusive).
	Totals(ctx context.Context, householdID, from, to string) (income, expense int64, err error)
	// CategoryTotals sums non-deleted transactions of one kind per category, largest first.
	CategoryTotals(ctx context.Context, householdID, from, to string, kind Kind) ([]CategoryTotal, error)
}
