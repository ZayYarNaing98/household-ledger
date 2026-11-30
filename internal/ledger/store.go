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
	ListMembers(ctx context.Context, householdID string) ([]Member, error)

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
