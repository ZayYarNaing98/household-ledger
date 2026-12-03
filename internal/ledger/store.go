package ledger

import (
	"context"
	"time"
)

// Store is everything the Service needs from persistence.
//
// The interface is defined here, by its consumer, so the ledger package does
// not depend on any database. internal/store implements it on top of SQLite
// and PostgreSQL.
//
// Every household-owned lookup takes householdID and must filter on it:
// that filter is what keeps families' data apart. Lookups return ErrNotFound
// when nothing matches.
type Store interface {
	// CreateHousehold stores a household with its categories and first admin,
	// all or nothing. It returns ErrUsernameTaken like CreateMember.
	CreateHousehold(ctx context.Context, h Household, cats []Category, admin Member, passwordHash string) error
	GetHousehold(ctx context.Context, id string) (Household, error)

	// CreateMember stores m with their password hash. It returns
	// ErrUsernameTaken if another member already has the username.
	CreateMember(ctx context.Context, m Member, passwordHash string) error
	GetMember(ctx context.Context, id string) (Member, error)

	// SetInvite stores a household's invite code, replacing its earlier one.
	SetInvite(ctx context.Context, householdID, codeHash string, expires time.Time) error
	// JoinHousehold uses up an unexpired invite code and stores m in its
	// household, all or nothing. It returns m with HouseholdID set,
	// ErrNotFound for a bad code, or ErrUsernameTaken.
	JoinHousehold(ctx context.Context, codeHash string, now time.Time, m Member, passwordHash string) (Member, error)

	// MemberByUsername returns the member and their password hash.
	MemberByUsername(ctx context.Context, username string) (Member, string, error)
	// SetCredentials sets a member's username and password hash. It returns
	// ErrUsernameTaken if another member already has the username.
	SetCredentials(ctx context.Context, memberID, username, passwordHash string) error
	ListMembers(ctx context.Context, householdID string) ([]Member, error)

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
