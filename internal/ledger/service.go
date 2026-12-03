package ledger

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ZayYarNaing98/household-ledger/internal/id"
)

// Limits on user input.
const (
	maxNameLen    = 80
	maxNoteLen    = 200
	maxAmount     = 1_000_000_000_000 // in minor units: 10 billion with 2 decimals
	defaultLimit  = 50
	maxLimit      = 500
	defaultTZ     = "UTC"
	defaultCurrcy = "USD"
)

var currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)

// defaultCategories are created with every new household.
var defaultCategories = []struct {
	Name string
	Kind Kind
}{
	{"Food", KindExpense},
	{"Transport", KindExpense},
	{"Bills", KindExpense},
	{"Shopping", KindExpense},
	{"Health", KindExpense},
	{"Other", KindExpense},
	{"Salary", KindIncome},
	{"Side job", KindIncome},
	{"Gift", KindIncome},
	{"Other", KindIncome},
}

// Service applies the ledger's rules. The web API and the CLI
// both go through it, so a rule written here holds everywhere.
//
// Methods that act for a person take an actor Member. The actor's
// HouseholdID is the only household those methods ever touch.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService returns a Service backed by store.
func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now}
}

// SetClock replaces the time source; tests use it to fix "today".
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// ---- Households and members -------------------------------------------------

// NewHousehold is the input to CreateHousehold and Register.
type NewHousehold struct {
	HouseholdName string `json:"household_name"`
	Currency      string `json:"currency"` // default USD
	Timezone      string `json:"timezone"` // default UTC

	// The first admin and their login.
	Name     string `json:"name"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// CreateHousehold creates a household, its default categories and its first
// admin, or nothing if any part fails.
func (s *Service) CreateHousehold(ctx context.Context, in NewHousehold) (Household, Member, error) {
	fail := func(err error) (Household, Member, error) { return Household{}, Member{}, err }

	name, err := cleanName("household_name", in.HouseholdName)
	if err != nil {
		return fail(err)
	}
	currency := strings.ToUpper(strings.TrimSpace(in.Currency))
	if currency == "" {
		currency = defaultCurrcy
	}
	if !currencyRE.MatchString(currency) {
		return fail(invalid("currency", "must be a 3-letter ISO 4217 code like USD"))
	}
	tz := strings.TrimSpace(in.Timezone)
	if tz == "" {
		tz = defaultTZ
	}
	// Go also accepts "Local", the server's own zone, which browsers do not know.
	if _, err := time.LoadLocation(tz); err != nil || tz == "Local" {
		return fail(invalid("timezone", "unknown timezone %q", tz))
	}
	h := Household{ID: id.New("hh"), Name: name, Currency: currency, Timezone: tz, CreatedAt: s.now().UTC()}
	admin, hash, err := s.newMember(h.ID, in.Name, RoleAdmin, in.Username, in.Password)
	if err != nil {
		return fail(err)
	}
	cats := make([]Category, len(defaultCategories))
	for i, c := range defaultCategories {
		cats[i] = Category{ID: id.New("cat"), HouseholdID: h.ID, Name: c.Name, Kind: c.Kind}
	}
	if err := s.store.CreateHousehold(ctx, h, cats, admin, hash); err != nil {
		return fail(usernameError(err, admin.Username))
	}
	return h, admin, nil
}

// Register is open to anyone: it creates a new household with the caller as
// its admin and signs them in. It never gives access to an existing household.
func (s *Service) Register(ctx context.Context, in NewHousehold) (Session, error) {
	_, admin, err := s.CreateHousehold(ctx, in)
	if err != nil {
		return Session{}, err
	}
	return s.newSession(ctx, admin)
}

// NewMember is the input to AddMember.
type NewMember struct {
	HouseholdID string
	Name        string
	Role        Role // default member
	Username    string
	Password    string
}

// AddMember adds a person to an existing household. It is an operator action
// (CLI), so it takes a household ID, not an actor.
func (s *Service) AddMember(ctx context.Context, in NewMember) (Member, error) {
	if _, err := s.store.GetHousehold(ctx, in.HouseholdID); err != nil {
		return Member{}, err
	}
	m, hash, err := s.newMember(in.HouseholdID, in.Name, in.Role, in.Username, in.Password)
	if err != nil {
		return Member{}, err
	}
	if err := s.store.CreateMember(ctx, m, hash); err != nil {
		return Member{}, usernameError(err, m.Username)
	}
	return m, nil
}

// newMember validates a person's details and hashes their password.
func (s *Service) newMember(householdID, name string, role Role, username, password string) (Member, string, error) {
	name, err := cleanName("name", name)
	if err != nil {
		return Member{}, "", err
	}
	if role == "" {
		role = RoleMember
	}
	if !role.Valid() {
		return Member{}, "", invalid("role", "must be admin or member")
	}
	username = NormalizeUsername(username)
	if err := CheckUsername(username); err != nil {
		return Member{}, "", err
	}
	if err := CheckNewPassword(password); err != nil {
		return Member{}, "", err
	}
	m := Member{
		ID: id.New("mem"), HouseholdID: householdID, Name: name, Role: role,
		Username: username, CreatedAt: s.now().UTC(),
	}
	return m, HashPassword(password), nil
}

// usernameError turns ErrUsernameTaken into a message for the username field.
func usernameError(err error, username string) error {
	if errors.Is(err, ErrUsernameTaken) {
		return invalid("username", "%q is already taken", username)
	}
	return err
}

// Household returns the actor's household.
func (s *Service) Household(ctx context.Context, actor Member) (Household, error) {
	return s.store.GetHousehold(ctx, actor.HouseholdID)
}

// Members lists the people in the actor's household.
func (s *Service) Members(ctx context.Context, actor Member) ([]Member, error) {
	return s.store.ListMembers(ctx, actor.HouseholdID)
}

// ---- Categories -------------------------------------------------------------

// Categories lists the actor's household categories.
func (s *Service) Categories(ctx context.Context, actor Member) ([]Category, error) {
	return s.store.ListCategories(ctx, actor.HouseholdID)
}

// NewCategory is the input to AddCategory.
type NewCategory struct {
	Name  string `json:"name"`
	Kind  Kind   `json:"kind"`
	Icon  string `json:"icon"`
	Color string `json:"color"`
}

// AddCategory creates a category in the actor's household.
func (s *Service) AddCategory(ctx context.Context, actor Member, in NewCategory) (Category, error) {
	name, err := cleanName("name", in.Name)
	if err != nil {
		return Category{}, err
	}
	if !in.Kind.Valid() {
		return Category{}, invalid("kind", "must be income or expense")
	}
	existing, err := s.store.ListCategories(ctx, actor.HouseholdID)
	if err != nil {
		return Category{}, err
	}
	for _, c := range existing {
		if c.Kind == in.Kind && strings.EqualFold(c.Name, name) {
			return Category{}, invalid("name", "a %s category named %q already exists", in.Kind, c.Name)
		}
	}
	c := Category{
		ID: id.New("cat"), HouseholdID: actor.HouseholdID, Name: name, Kind: in.Kind,
		Icon: strings.TrimSpace(in.Icon), Color: strings.TrimSpace(in.Color),
	}
	if err := s.store.CreateCategory(ctx, c); err != nil {
		return Category{}, err
	}
	return c, nil
}

// ---- Transactions -----------------------------------------------------------

// NewTransaction is the input to AddTransaction.
type NewTransaction struct {
	Kind       Kind   `json:"kind"` // optional: taken from the category when empty
	Amount     int64  `json:"amount"`
	CategoryID string `json:"category_id"`
	Note       string `json:"note"`
	OccurredOn string `json:"occurred_on"` // optional: today in the household's timezone
	Source     Source `json:"source"`      // optional: api
}

// AddTransaction records an entry for the actor.
func (s *Service) AddTransaction(ctx context.Context, actor Member, in NewTransaction) (Transaction, error) {
	h, err := s.store.GetHousehold(ctx, actor.HouseholdID)
	if err != nil {
		return Transaction{}, err
	}
	cat, err := s.category(ctx, actor.HouseholdID, in.CategoryID)
	if err != nil {
		return Transaction{}, err
	}
	kind := in.Kind
	if kind == "" {
		kind = cat.Kind
	}
	if !kind.Valid() {
		return Transaction{}, invalid("kind", "must be income or expense")
	}
	if kind != cat.Kind {
		return Transaction{}, invalid("category_id", "%q is an %s category", cat.Name, cat.Kind)
	}
	if err := checkAmount(in.Amount); err != nil {
		return Transaction{}, err
	}
	note, err := cleanNote(in.Note)
	if err != nil {
		return Transaction{}, err
	}
	date := in.OccurredOn
	if date == "" {
		date = s.today(h)
	} else if err := checkDate("occurred_on", date); err != nil {
		return Transaction{}, err
	}
	source := in.Source
	if source == "" {
		source = SourceAPI
	}
	if !source.Valid() {
		return Transaction{}, invalid("source", "must be web or api")
	}

	t := Transaction{
		ID: id.New("tx"), HouseholdID: actor.HouseholdID, MemberID: actor.ID,
		CategoryID: cat.ID, Kind: kind, Amount: in.Amount, Note: note,
		OccurredOn: date, Source: source, CreatedAt: s.now().UTC(),
	}
	if err := s.store.CreateTransaction(ctx, t); err != nil {
		return Transaction{}, err
	}
	return t, nil
}

// TransactionPatch changes some fields of a transaction; nil means unchanged.
// Changing the category also changes the kind to match it.
type TransactionPatch struct {
	Amount     *int64  `json:"amount"`
	CategoryID *string `json:"category_id"`
	Note       *string `json:"note"`
	OccurredOn *string `json:"occurred_on"`
}

// GetTransaction returns one non-deleted transaction from the actor's household.
func (s *Service) GetTransaction(ctx context.Context, actor Member, id string) (Transaction, error) {
	t, err := s.store.GetTransaction(ctx, actor.HouseholdID, id)
	if err != nil {
		return Transaction{}, err
	}
	if t.DeletedAt != nil {
		return Transaction{}, ErrNotFound
	}
	return t, nil
}

// UpdateTransaction applies p to a transaction the actor may edit.
func (s *Service) UpdateTransaction(ctx context.Context, actor Member, id string, p TransactionPatch) (Transaction, error) {
	t, err := s.editable(ctx, actor, id)
	if err != nil {
		return Transaction{}, err
	}
	if t.DeletedAt != nil {
		return Transaction{}, ErrNotFound
	}
	if p.Amount != nil {
		if err := checkAmount(*p.Amount); err != nil {
			return Transaction{}, err
		}
		t.Amount = *p.Amount
	}
	if p.CategoryID != nil {
		cat, err := s.category(ctx, actor.HouseholdID, *p.CategoryID)
		if err != nil {
			return Transaction{}, err
		}
		t.CategoryID, t.Kind = cat.ID, cat.Kind
	}
	if p.Note != nil {
		note, err := cleanNote(*p.Note)
		if err != nil {
			return Transaction{}, err
		}
		t.Note = note
	}
	if p.OccurredOn != nil {
		if err := checkDate("occurred_on", *p.OccurredOn); err != nil {
			return Transaction{}, err
		}
		t.OccurredOn = *p.OccurredOn
	}
	if err := s.store.UpdateTransaction(ctx, t); err != nil {
		return Transaction{}, err
	}
	return t, nil
}

// DeleteTransaction soft-deletes a transaction the actor may edit.
// RestoreTransaction undoes it.
func (s *Service) DeleteTransaction(ctx context.Context, actor Member, id string) (Transaction, error) {
	t, err := s.editable(ctx, actor, id)
	if err != nil {
		return Transaction{}, err
	}
	if t.DeletedAt != nil {
		return Transaction{}, ErrNotFound
	}
	now := s.now().UTC()
	if err := s.store.SetTransactionDeleted(ctx, actor.HouseholdID, id, &now); err != nil {
		return Transaction{}, err
	}
	t.DeletedAt = &now
	return t, nil
}

// RestoreTransaction brings back a soft-deleted transaction.
func (s *Service) RestoreTransaction(ctx context.Context, actor Member, id string) (Transaction, error) {
	t, err := s.editable(ctx, actor, id)
	if err != nil {
		return Transaction{}, err
	}
	if t.DeletedAt == nil {
		return t, nil
	}
	if err := s.store.SetTransactionDeleted(ctx, actor.HouseholdID, id, nil); err != nil {
		return Transaction{}, err
	}
	t.DeletedAt = nil
	return t, nil
}

// Undo soft-deletes the actor's most recently entered transaction.
func (s *Service) Undo(ctx context.Context, actor Member) (Transaction, error) {
	latest, err := s.store.ListTransactions(ctx, actor.HouseholdID, Filter{MemberID: actor.ID, Limit: 1, ByEntryTime: true})
	if err != nil {
		return Transaction{}, err
	}
	if len(latest) == 0 {
		return Transaction{}, ErrNotFound
	}
	return s.DeleteTransaction(ctx, actor, latest[0].ID)
}

// Transactions lists the actor's household transactions, newest first.
func (s *Service) Transactions(ctx context.Context, actor Member, f Filter) ([]Transaction, error) {
	if f.From != "" {
		if err := checkDate("from", f.From); err != nil {
			return nil, err
		}
	}
	if f.To != "" {
		if err := checkDate("to", f.To); err != nil {
			return nil, err
		}
	}
	if f.Kind != "" && !f.Kind.Valid() {
		return nil, invalid("kind", "must be income or expense")
	}
	switch {
	case f.Limit <= 0:
		f.Limit = defaultLimit
	case f.Limit > maxLimit:
		f.Limit = maxLimit
	}
	return s.store.ListTransactions(ctx, actor.HouseholdID, f)
}

// ---- Reports ----------------------------------------------------------------

// Summary returns income, expense and balance for a day or a month.
// period is "day" or "month" (default); date is YYYY-MM-DD or YYYY-MM and
// defaults to today in the household's timezone.
func (s *Service) Summary(ctx context.Context, actor Member, period, date string) (Summary, error) {
	h, err := s.store.GetHousehold(ctx, actor.HouseholdID)
	if err != nil {
		return Summary{}, err
	}
	from, to, err := periodRange(period, date, s.today(h))
	if err != nil {
		return Summary{}, err
	}
	income, expense, err := s.store.Totals(ctx, h.ID, from, to)
	if err != nil {
		return Summary{}, err
	}
	return Summary{From: from, To: to, Income: income, Expense: expense, Balance: income - expense, Currency: h.Currency}, nil
}

// CategoryTotals returns per-category totals of one kind (default expense)
// for a month (YYYY-MM, default this month).
func (s *Service) CategoryTotals(ctx context.Context, actor Member, month string, kind Kind) ([]CategoryTotal, error) {
	h, err := s.store.GetHousehold(ctx, actor.HouseholdID)
	if err != nil {
		return nil, err
	}
	if kind == "" {
		kind = KindExpense
	}
	if !kind.Valid() {
		return nil, invalid("kind", "must be income or expense")
	}
	from, to, err := periodRange("month", month, s.today(h))
	if err != nil {
		return nil, err
	}
	return s.store.CategoryTotals(ctx, h.ID, from, to, kind)
}

// ---- Helpers ----------------------------------------------------------------

// editable loads a transaction (deleted or not) and checks the actor may
// change it: its creator or a household admin.
func (s *Service) editable(ctx context.Context, actor Member, id string) (Transaction, error) {
	t, err := s.store.GetTransaction(ctx, actor.HouseholdID, id)
	if err != nil {
		return Transaction{}, err
	}
	if !actor.IsAdmin() && t.MemberID != actor.ID {
		return Transaction{}, ErrForbidden
	}
	return t, nil
}

func (s *Service) category(ctx context.Context, householdID, id string) (Category, error) {
	if strings.TrimSpace(id) == "" {
		return Category{}, invalid("category_id", "is required")
	}
	c, err := s.store.GetCategory(ctx, householdID, id)
	if errors.Is(err, ErrNotFound) {
		return Category{}, invalid("category_id", "unknown category")
	}
	return c, err
}

func (s *Service) today(h Household) string {
	loc, err := time.LoadLocation(h.Timezone)
	if err != nil {
		loc = time.UTC
	}
	return s.now().In(loc).Format(DateLayout)
}

// MonthRange returns the first and last day of month (YYYY-MM or YYYY-MM-DD).
func MonthRange(month string) (from, to string, err error) {
	if month == "" {
		return "", "", invalid("month", "is required")
	}
	return periodRange("month", month, month)
}

// periodRange turns ("month", "2026-11") into ("2026-11-01", "2026-11-30").
func periodRange(period, date, today string) (from, to string, err error) {
	if date == "" {
		date = today
	}
	switch period {
	case "day":
		if err := checkDate("date", date); err != nil {
			return "", "", err
		}
		return date, date, nil
	case "", "month":
		month := date
		if len(month) == len("2006-01-02") {
			month = month[:7]
		}
		first, err := time.Parse("2006-01", month)
		if err != nil {
			return "", "", invalid("date", "must be YYYY-MM or YYYY-MM-DD")
		}
		last := first.AddDate(0, 1, -1)
		return first.Format(DateLayout), last.Format(DateLayout), nil
	default:
		return "", "", invalid("period", "must be day or month")
	}
}

func cleanName(field, v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", invalid(field, "is required")
	}
	if utf8.RuneCountInString(v) > maxNameLen {
		return "", invalid(field, "must be at most %d characters", maxNameLen)
	}
	return v, nil
}

func cleanNote(v string) (string, error) {
	v = strings.TrimSpace(v)
	if utf8.RuneCountInString(v) > maxNoteLen {
		return "", invalid("note", "must be at most %d characters", maxNoteLen)
	}
	return v, nil
}

func checkAmount(a int64) error {
	if a <= 0 {
		return invalid("amount", "must be greater than 0 (in minor units, e.g. cents)")
	}
	if a > maxAmount {
		return invalid("amount", "is too large")
	}
	return nil
}

func checkDate(field, v string) error {
	if _, err := time.Parse(DateLayout, v); err != nil {
		return invalid(field, "must be a date in YYYY-MM-DD form")
	}
	return nil
}
