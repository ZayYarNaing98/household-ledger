// Package ledger holds the household ledger's domain types and business rules.
//
// It has no knowledge of HTTP, SQL or Discord: those live in other packages and
// talk to this one through the Service type and the Store interface.
package ledger

import "time"

// Kind says whether money came in or went out.
type Kind string

const (
	KindIncome  Kind = "income"
	KindExpense Kind = "expense"
)

// Valid reports whether k is a known kind.
func (k Kind) Valid() bool { return k == KindIncome || k == KindExpense }

// Role controls what a member may change.
type Role string

const (
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// Valid reports whether r is a known role.
func (r Role) Valid() bool { return r == RoleAdmin || r == RoleMember }

// Source records where a transaction was entered.
type Source string

const (
	SourceWeb     Source = "web"
	SourceDiscord Source = "discord"
	SourceAPI     Source = "api"
)

// Valid reports whether s is a known source.
func (s Source) Valid() bool { return s == SourceWeb || s == SourceDiscord || s == SourceAPI }

// DateLayout is the format of every calendar date in the API and database.
const DateLayout = "2006-01-02"

// Household is one family's ledger. All other records belong to exactly one.
type Household struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Currency  string    `json:"currency"` // ISO 4217, e.g. "USD"
	Timezone  string    `json:"timezone"` // IANA, e.g. "Asia/Bangkok"; decides what "today" means
	CreatedAt time.Time `json:"created_at"`
}

// Member is a person who can read and write a household's ledger.
type Member struct {
	ID          string    `json:"id"`
	HouseholdID string    `json:"household_id"`
	Name        string    `json:"name"`
	Role        Role      `json:"role"`
	Username    string    `json:"username,omitempty"` // empty when the member has no password login
	DiscordID   string    `json:"discord_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// IsAdmin reports whether the member may change other members' entries.
func (m Member) IsAdmin() bool { return m.Role == RoleAdmin }

// Category groups transactions, for example "Food" or "Salary".
type Category struct {
	ID          string `json:"id"`
	HouseholdID string `json:"household_id"`
	Name        string `json:"name"`
	Kind        Kind   `json:"kind"`
	Icon        string `json:"icon,omitempty"`
	Color       string `json:"color,omitempty"`
}

// Transaction is one income or expense entry.
//
// Amount is in the currency's smallest unit (cents for USD) so sums never
// suffer floating-point rounding.
type Transaction struct {
	ID          string     `json:"id"`
	HouseholdID string     `json:"household_id"`
	MemberID    string     `json:"member_id,omitempty"`
	CategoryID  string     `json:"category_id"`
	Kind        Kind       `json:"kind"`
	Amount      int64      `json:"amount"`
	Note        string     `json:"note,omitempty"`
	OccurredOn  string     `json:"occurred_on"` // YYYY-MM-DD in the household's timezone
	Source      Source     `json:"source"`
	CreatedAt   time.Time  `json:"created_at"`
	DeletedAt   *time.Time `json:"deleted_at,omitempty"`
}

// Filter narrows a transaction listing. Zero values mean "no filter".
type Filter struct {
	From       string // inclusive YYYY-MM-DD
	To         string // inclusive YYYY-MM-DD
	Kind       Kind
	CategoryID string
	MemberID   string
	Limit      int
	// ByEntryTime sorts by when entries were recorded instead of their date.
	ByEntryTime bool
}

// Summary is the income, expense and balance over a date range.
type Summary struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Income   int64  `json:"income"`
	Expense  int64  `json:"expense"`
	Balance  int64  `json:"balance"`
	Currency string `json:"currency"`
}

// CategoryTotal is the sum of one category's transactions over a range.
type CategoryTotal struct {
	CategoryID string `json:"category_id"`
	Name       string `json:"name"`
	Kind       Kind   `json:"kind"`
	Total      int64  `json:"total"`
	Count      int64  `json:"count"`
}
