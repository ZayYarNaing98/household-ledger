package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
)

// Store implements ledger.Store on top of a DB.
type Store struct {
	db DB
}

// New returns a Store that runs its SQL on db.
func New(db DB) *Store { return &Store{db: db} }

// Compile-time check that *Store satisfies the interface.
var _ ledger.Store = (*Store)(nil)

// ---- Households -------------------------------------------------------------

func (s *Store) CreateHousehold(ctx context.Context, h ledger.Household) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO households (id, name, currency, timezone, created_at) VALUES (?, ?, ?, ?, ?)`,
		h.ID, h.Name, h.Currency, h.Timezone, formatTime(h.CreatedAt))
	return err
}

func (s *Store) GetHousehold(ctx context.Context, id string) (ledger.Household, error) {
	rows, err := s.db.Query(ctx,
		`SELECT id, name, currency, timezone, created_at FROM households WHERE id = ?`, id)
	if err != nil {
		return ledger.Household{}, err
	}
	if len(rows) == 0 {
		return ledger.Household{}, ledger.ErrNotFound
	}
	r := rows[0]
	created, err := parseTime(r.String("created_at"))
	if err != nil {
		return ledger.Household{}, err
	}
	return ledger.Household{
		ID: r.String("id"), Name: r.String("name"), Currency: r.String("currency"),
		Timezone: r.String("timezone"), CreatedAt: created,
	}, nil
}

// ---- Members ----------------------------------------------------------------

// memberColsOf lists member columns, prefixed for joins ("m.").
func memberColsOf(p string) string {
	return p + `id AS id, ` + p + `household_id AS household_id, ` + p + `name AS name, ` + p + `role AS role, ` +
		`COALESCE(` + p + `username, '') AS username, COALESCE(` + p + `discord_id, '') AS discord_id, ` +
		p + `created_at AS created_at`
}

var memberCols = memberColsOf("")

func (s *Store) CreateMember(ctx context.Context, m ledger.Member, tokenHash string) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO members (id, household_id, name, role, discord_id, api_token_hash, created_at)
		 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?)`,
		m.ID, m.HouseholdID, m.Name, string(m.Role), m.DiscordID, tokenHash, formatTime(m.CreatedAt))
	return err
}

func (s *Store) MemberByTokenHash(ctx context.Context, tokenHash string) (ledger.Member, error) {
	return s.oneMember(ctx, `SELECT `+memberCols+` FROM members WHERE api_token_hash = ?`, tokenHash)
}

func (s *Store) MemberByDiscordID(ctx context.Context, discordID string) (ledger.Member, error) {
	return s.oneMember(ctx, `SELECT `+memberCols+` FROM members WHERE discord_id = ?`, discordID)
}

func (s *Store) GetMember(ctx context.Context, id string) (ledger.Member, error) {
	return s.oneMember(ctx, `SELECT `+memberCols+` FROM members WHERE id = ?`, id)
}

func (s *Store) MemberByUsername(ctx context.Context, username string) (ledger.Member, string, error) {
	if username == "" {
		return ledger.Member{}, "", ledger.ErrNotFound
	}
	rows, err := s.db.Query(ctx,
		`SELECT `+memberCols+`, COALESCE(password_hash, '') AS password_hash FROM members WHERE username = ?`, username)
	if err != nil {
		return ledger.Member{}, "", err
	}
	if len(rows) == 0 || rows[0].String("password_hash") == "" {
		return ledger.Member{}, "", ledger.ErrNotFound
	}
	m, err := scanMember(rows[0])
	return m, rows[0].String("password_hash"), err
}

func (s *Store) SetCredentials(ctx context.Context, memberID, username, passwordHash string) error {
	taken, err := s.db.Query(ctx, `SELECT id FROM members WHERE username = ? AND id <> ?`, username, memberID)
	if err != nil {
		return err
	}
	if len(taken) > 0 {
		return ledger.ErrUsernameTaken
	}
	n, err := s.db.Exec(ctx, `UPDATE members SET username = ?, password_hash = ? WHERE id = ?`,
		username, passwordHash, memberID)
	if err != nil {
		// Two people choosing the same name at the same moment.
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return ledger.ErrUsernameTaken
		}
		return err
	}
	if n == 0 {
		return ledger.ErrNotFound
	}
	return nil
}

func (s *Store) SetDiscordID(ctx context.Context, memberID, discordID string) error {
	if discordID != "" {
		taken, err := s.db.Query(ctx, `SELECT id FROM members WHERE discord_id = ? AND id <> ?`, discordID, memberID)
		if err != nil {
			return err
		}
		if len(taken) > 0 {
			return ledger.ErrDiscordTaken
		}
	}
	n, err := s.db.Exec(ctx, `UPDATE members SET discord_id = NULLIF(?, '') WHERE id = ?`, discordID, memberID)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return ledger.ErrDiscordTaken
		}
		return err
	}
	if n == 0 {
		return ledger.ErrNotFound
	}
	return nil
}

// ---- Discord link codes -----------------------------------------------------

func (s *Store) ReplaceLinkCode(ctx context.Context, codeHash, memberID string, expires time.Time) error {
	if _, err := s.db.Exec(ctx, `DELETE FROM discord_link_codes WHERE member_id = ?`, memberID); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx,
		`INSERT INTO discord_link_codes (code_hash, member_id, expires_at) VALUES (?, ?, ?)`,
		codeHash, memberID, formatTime(expires))
	return err
}

func (s *Store) TakeLinkCode(ctx context.Context, codeHash string, now time.Time) (string, error) {
	rows, err := s.db.Query(ctx,
		`SELECT member_id FROM discord_link_codes WHERE code_hash = ? AND expires_at > ?`, codeHash, formatTime(now))
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", ledger.ErrNotFound
	}
	// Delete by hash; if a parallel request already took it, n is 0 and this one loses.
	n, err := s.db.Exec(ctx, `DELETE FROM discord_link_codes WHERE code_hash = ?`, codeHash)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", ledger.ErrNotFound
	}
	return rows[0].String("member_id"), nil
}

// ---- Sessions ---------------------------------------------------------------

func (s *Store) CreateSession(ctx context.Context, tokenHash, memberID string, created, expires time.Time) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO sessions (token_hash, member_id, created_at, expires_at) VALUES (?, ?, ?, ?)`,
		tokenHash, memberID, formatTime(created), formatTime(expires))
	return err
}

func (s *Store) MemberBySession(ctx context.Context, tokenHash string, now time.Time) (ledger.Member, error) {
	return s.oneMember(ctx,
		`SELECT `+memberColsOf("m.")+` FROM sessions s JOIN members m ON m.id = s.member_id
		 WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, formatTime(now))
}

func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteMemberSessions(ctx context.Context, memberID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE member_id = ?`, memberID)
	return err
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, formatTime(now))
	return err
}

func (s *Store) ListMembers(ctx context.Context, householdID string) ([]ledger.Member, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+memberCols+` FROM members WHERE household_id = ? ORDER BY created_at`, householdID)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.Member, 0, len(rows))
	for _, r := range rows {
		m, err := scanMember(r)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// oneMember runs a query for at most one member. The first argument is the
// lookup key; an empty key matches nothing.
func (s *Store) oneMember(ctx context.Context, query string, key string, more ...any) (ledger.Member, error) {
	if key == "" {
		return ledger.Member{}, ledger.ErrNotFound
	}
	rows, err := s.db.Query(ctx, query, append([]any{key}, more...)...)
	if err != nil {
		return ledger.Member{}, err
	}
	if len(rows) == 0 {
		return ledger.Member{}, ledger.ErrNotFound
	}
	return scanMember(rows[0])
}

func scanMember(r Row) (ledger.Member, error) {
	created, err := parseTime(r.String("created_at"))
	if err != nil {
		return ledger.Member{}, err
	}
	return ledger.Member{
		ID: r.String("id"), HouseholdID: r.String("household_id"), Name: r.String("name"),
		Role: ledger.Role(r.String("role")), Username: r.String("username"), DiscordID: r.String("discord_id"),
		CreatedAt: created,
	}, nil
}

// ---- Categories -------------------------------------------------------------

const categoryCols = `id, household_id, name, kind, COALESCE(icon, '') AS icon, COALESCE(color, '') AS color`

func (s *Store) CreateCategory(ctx context.Context, c ledger.Category) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO categories (id, household_id, name, kind, icon, color)
		 VALUES (?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''))`,
		c.ID, c.HouseholdID, c.Name, string(c.Kind), c.Icon, c.Color)
	return err
}

func (s *Store) GetCategory(ctx context.Context, householdID, id string) (ledger.Category, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+categoryCols+` FROM categories WHERE household_id = ? AND id = ?`, householdID, id)
	if err != nil {
		return ledger.Category{}, err
	}
	if len(rows) == 0 {
		return ledger.Category{}, ledger.ErrNotFound
	}
	return scanCategory(rows[0]), nil
}

func (s *Store) ListCategories(ctx context.Context, householdID string) ([]ledger.Category, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+categoryCols+` FROM categories WHERE household_id = ? ORDER BY kind, name`, householdID)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.Category, 0, len(rows))
	for _, r := range rows {
		out = append(out, scanCategory(r))
	}
	return out, nil
}

func scanCategory(r Row) ledger.Category {
	return ledger.Category{
		ID: r.String("id"), HouseholdID: r.String("household_id"), Name: r.String("name"),
		Kind: ledger.Kind(r.String("kind")), Icon: r.String("icon"), Color: r.String("color"),
	}
}

// ---- Transactions -----------------------------------------------------------

const txCols = `id, household_id, COALESCE(member_id, '') AS member_id, category_id, kind, amount,
	COALESCE(note, '') AS note, occurred_on, source, created_at, COALESCE(deleted_at, '') AS deleted_at`

func (s *Store) CreateTransaction(ctx context.Context, t ledger.Transaction) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO transactions (id, household_id, member_id, category_id, kind, amount, note, occurred_on, source, created_at)
		 VALUES (?, ?, NULLIF(?, ''), ?, ?, ?, NULLIF(?, ''), ?, ?, ?)`,
		t.ID, t.HouseholdID, t.MemberID, t.CategoryID, string(t.Kind), t.Amount,
		t.Note, t.OccurredOn, string(t.Source), formatTime(t.CreatedAt))
	return err
}

func (s *Store) GetTransaction(ctx context.Context, householdID, id string) (ledger.Transaction, error) {
	rows, err := s.db.Query(ctx,
		`SELECT `+txCols+` FROM transactions WHERE household_id = ? AND id = ?`, householdID, id)
	if err != nil {
		return ledger.Transaction{}, err
	}
	if len(rows) == 0 {
		return ledger.Transaction{}, ledger.ErrNotFound
	}
	return scanTransaction(rows[0])
}

func (s *Store) UpdateTransaction(ctx context.Context, t ledger.Transaction) error {
	n, err := s.db.Exec(ctx,
		`UPDATE transactions SET category_id = ?, kind = ?, amount = ?, note = NULLIF(?, ''), occurred_on = ?
		 WHERE household_id = ? AND id = ?`,
		t.CategoryID, string(t.Kind), t.Amount, t.Note, t.OccurredOn, t.HouseholdID, t.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return ledger.ErrNotFound
	}
	return nil
}

func (s *Store) SetTransactionDeleted(ctx context.Context, householdID, id string, at *time.Time) error {
	value := ""
	if at != nil {
		value = formatTime(*at)
	}
	n, err := s.db.Exec(ctx,
		`UPDATE transactions SET deleted_at = NULLIF(?, '') WHERE household_id = ? AND id = ?`,
		value, householdID, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ledger.ErrNotFound
	}
	return nil
}

func (s *Store) ListTransactions(ctx context.Context, householdID string, f ledger.Filter) ([]ledger.Transaction, error) {
	var (
		where = []string{"household_id = ?", "deleted_at IS NULL"}
		args  = []any{householdID}
	)
	add := func(cond string, v string) {
		if v != "" {
			where = append(where, cond)
			args = append(args, v)
		}
	}
	add("occurred_on >= ?", f.From)
	add("occurred_on <= ?", f.To)
	add("kind = ?", string(f.Kind))
	add("category_id = ?", f.CategoryID)
	add("member_id = ?", f.MemberID)

	order := "occurred_on DESC, created_at DESC, id DESC"
	if f.ByEntryTime {
		order = "created_at DESC, id DESC"
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 50
	}
	// LIMIT is formatted, not bound: it is an int we control, and D1 binds
	// parameters as text, which SQLite rejects for LIMIT.
	query := fmt.Sprintf(`SELECT %s FROM transactions WHERE %s ORDER BY %s LIMIT %d`,
		txCols, strings.Join(where, " AND "), order, limit)

	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.Transaction, 0, len(rows))
	for _, r := range rows {
		t, err := scanTransaction(r)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func scanTransaction(r Row) (ledger.Transaction, error) {
	amount, err := r.Int("amount")
	if err != nil {
		return ledger.Transaction{}, err
	}
	created, err := parseTime(r.String("created_at"))
	if err != nil {
		return ledger.Transaction{}, err
	}
	t := ledger.Transaction{
		ID: r.String("id"), HouseholdID: r.String("household_id"), MemberID: r.String("member_id"),
		CategoryID: r.String("category_id"), Kind: ledger.Kind(r.String("kind")), Amount: amount,
		Note: r.String("note"), OccurredOn: r.String("occurred_on"), Source: ledger.Source(r.String("source")),
		CreatedAt: created,
	}
	if d := r.String("deleted_at"); d != "" {
		deleted, err := parseTime(d)
		if err != nil {
			return ledger.Transaction{}, err
		}
		t.DeletedAt = &deleted
	}
	return t, nil
}

// ---- Reports ----------------------------------------------------------------

func (s *Store) Totals(ctx context.Context, householdID, from, to string) (int64, int64, error) {
	rows, err := s.db.Query(ctx,
		`SELECT COALESCE(SUM(CASE WHEN kind = 'income'  THEN amount END), 0) AS income,
		        COALESCE(SUM(CASE WHEN kind = 'expense' THEN amount END), 0) AS expense
		 FROM transactions
		 WHERE household_id = ? AND deleted_at IS NULL AND occurred_on BETWEEN ? AND ?`,
		householdID, from, to)
	if err != nil {
		return 0, 0, err
	}
	if len(rows) == 0 {
		return 0, 0, nil
	}
	income, err := rows[0].Int("income")
	if err != nil {
		return 0, 0, err
	}
	expense, err := rows[0].Int("expense")
	if err != nil {
		return 0, 0, err
	}
	return income, expense, nil
}

func (s *Store) CategoryTotals(ctx context.Context, householdID, from, to string, kind ledger.Kind) ([]ledger.CategoryTotal, error) {
	rows, err := s.db.Query(ctx,
		`SELECT c.id AS category_id, c.name AS name, c.kind AS kind,
		        SUM(t.amount) AS total, COUNT(*) AS n
		 FROM transactions t
		 JOIN categories c ON c.id = t.category_id AND c.household_id = t.household_id
		 WHERE t.household_id = ? AND t.deleted_at IS NULL AND t.kind = ?
		   AND t.occurred_on BETWEEN ? AND ?
		 GROUP BY c.id, c.name, c.kind
		 ORDER BY total DESC, c.name`,
		householdID, string(kind), from, to)
	if err != nil {
		return nil, err
	}
	out := make([]ledger.CategoryTotal, 0, len(rows))
	for _, r := range rows {
		total, err := r.Int("total")
		if err != nil {
			return nil, err
		}
		n, err := r.Int("n")
		if err != nil {
			return nil, err
		}
		out = append(out, ledger.CategoryTotal{
			CategoryID: r.String("category_id"), Name: r.String("name"),
			Kind: ledger.Kind(r.String("kind")), Total: total, Count: n,
		})
	}
	return out, nil
}
