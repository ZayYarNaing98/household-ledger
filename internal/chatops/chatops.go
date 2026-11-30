// Package chatops turns chat commands into ledger actions and plain replies.
//
// It knows nothing about Discord: an adapter (internal/chatops/discord)
// parses the platform's requests, calls a Bot method and renders the Reply.
// A Slack or Telegram adapter would reuse Bot unchanged.
package chatops

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/money"
)

// Tone hints how a reply should look (an adapter may map it to a colour).
type Tone int

const (
	ToneNeutral Tone = iota
	ToneSuccess
	ToneIncome
	ToneExpense
	ToneDanger
)

// Field is a labelled value in a reply.
type Field struct {
	Name, Value string
	Inline      bool
}

// Reply is a platform-neutral message.
type Reply struct {
	Title  string
	Text   string
	Fields []Field
	Tone   Tone
}

// ErrNotLinked means the chat user has not linked their account yet.
var ErrNotLinked = errors.New("chat account not linked")

// Bot runs chat commands against the ledger.
type Bot struct {
	svc *ledger.Service
}

// New returns a Bot backed by svc.
func New(svc *ledger.Service) *Bot { return &Bot{svc: svc} }

// Member returns the member linked to a Discord user, or ErrNotLinked.
func (b *Bot) Member(ctx context.Context, discordUserID string) (ledger.Member, error) {
	m, err := b.svc.MemberByDiscordID(ctx, discordUserID)
	if errors.Is(err, ledger.ErrUnauthorized) {
		return ledger.Member{}, ErrNotLinked
	}
	return m, err
}

// Link connects a chat account using a code from the web UI.
func (b *Bot) Link(ctx context.Context, code, discordUserID string) (Reply, error) {
	m, err := b.svc.LinkDiscord(ctx, code, discordUserID)
	switch {
	case errors.Is(err, ledger.ErrNotFound):
		return Reply{Title: "That code didn't work", Tone: ToneDanger,
			Text: "It may be mistyped or older than 10 minutes. Get a new one in the web app under your account."}, nil
	case errors.Is(err, ledger.ErrDiscordTaken):
		return Reply{Title: "Already linked", Tone: ToneDanger,
			Text: "This Discord account is linked to another member. Unlink it there first."}, nil
	case err != nil:
		return Reply{}, err
	}
	return Reply{Title: "Linked", Tone: ToneSuccess,
		Text: fmt.Sprintf("You're signed in as %s. Try /add or /today.", m.Name)}, nil
}

// AddInput is what someone typed for a new entry. Amount is text like "12.50".
type AddInput struct {
	Kind     ledger.Kind
	Amount   string
	Category string // a category ID (from autocomplete) or a name
	Note     string
	Date     string // "", "today", "yesterday" or YYYY-MM-DD
}

// Add records an entry and returns a confirmation.
func (b *Bot) Add(ctx context.Context, actor ledger.Member, in AddInput) (ledger.Transaction, Reply, error) {
	h, err := b.svc.Household(ctx, actor)
	if err != nil {
		return ledger.Transaction{}, Reply{}, err
	}
	kind := in.Kind
	if kind == "" {
		kind = ledger.KindExpense
	}
	amount, err := money.Parse(in.Amount, h.Currency)
	if err != nil {
		example := "12"
		if d := money.Digits(h.Currency); d > 0 {
			example += "." + strings.Repeat("5", 1) + strings.Repeat("0", d-1)
		}
		return ledger.Transaction{}, Reply{}, &ledger.ValidationError{Field: "amount",
			Message: fmt.Sprintf("%q isn't an amount; type a number like %s", in.Amount, example)}
	}
	cat, err := b.findCategory(ctx, actor, kind, in.Category)
	if err != nil {
		return ledger.Transaction{}, Reply{}, err
	}
	date, err := b.resolveDate(ctx, actor, in.Date)
	if err != nil {
		return ledger.Transaction{}, Reply{}, err
	}
	tx, err := b.svc.AddTransaction(ctx, actor, ledger.NewTransaction{
		Kind: kind, Amount: amount, CategoryID: cat.ID, Note: in.Note, OccurredOn: date, Source: ledger.SourceDiscord,
	})
	if err != nil {
		return ledger.Transaction{}, Reply{}, err
	}
	today, err := b.svc.Summary(ctx, actor, "day", "")
	if err != nil {
		return ledger.Transaction{}, Reply{}, err
	}
	reply := Reply{
		Title: fmt.Sprintf("Saved %s · %s", signed(tx, h.Currency), cat.Name),
		Text:  describeLine(tx, actor.Name, today.From),
		Tone:  toneFor(tx.Kind),
		Fields: []Field{
			{Name: "Today", Value: money.Format(today.Income-today.Expense, h.Currency), Inline: true},
		},
	}
	return tx, reply, nil
}

// Today lists today's entries and totals.
func (b *Bot) Today(ctx context.Context, actor ledger.Member) (Reply, error) {
	h, err := b.svc.Household(ctx, actor)
	if err != nil {
		return Reply{}, err
	}
	sum, err := b.svc.Summary(ctx, actor, "day", "")
	if err != nil {
		return Reply{}, err
	}
	txs, err := b.svc.Transactions(ctx, actor, ledger.Filter{From: sum.From, To: sum.To, Limit: 15})
	if err != nil {
		return Reply{}, err
	}
	names, err := b.categoryNames(ctx, actor)
	if err != nil {
		return Reply{}, err
	}
	members, err := b.memberNames(ctx, actor)
	if err != nil {
		return Reply{}, err
	}
	r := Reply{Title: "Today · " + prettyDate(sum.From), Tone: ToneNeutral}
	if len(txs) == 0 {
		r.Text = "No entries yet today."
	} else {
		lines := make([]string, len(txs))
		for i, t := range txs {
			lines[i] = fmt.Sprintf("%s  %s · %s", signed(t, h.Currency), label(t, names), members[t.MemberID])
		}
		r.Text = strings.Join(lines, "\n")
	}
	r.Fields = summaryFields(sum, h.Currency)
	return r, nil
}

// Month summarises a month (YYYY-MM, default this month) with its top categories.
func (b *Bot) Month(ctx context.Context, actor ledger.Member, month string) (Reply, error) {
	h, err := b.svc.Household(ctx, actor)
	if err != nil {
		return Reply{}, err
	}
	sum, err := b.svc.Summary(ctx, actor, "month", month)
	if err != nil {
		return Reply{}, err
	}
	totals, err := b.svc.CategoryTotals(ctx, actor, sum.From, ledger.KindExpense)
	if err != nil {
		return Reply{}, err
	}
	r := Reply{Title: prettyMonth(sum.From), Fields: summaryFields(sum, h.Currency)}
	if len(totals) > 0 {
		top := make([]string, 0, 3)
		for i, c := range totals {
			if i == 3 {
				break
			}
			top = append(top, fmt.Sprintf("%s %s", c.Name, money.Format(c.Total, h.Currency)))
		}
		r.Text = "Top spending: " + strings.Join(top, " · ")
	} else {
		r.Text = "No expenses this month."
	}
	return r, nil
}

// DeleteCandidate is an entry offered for deletion, with a short label.
type DeleteCandidate struct {
	ID    string
	Label string
}

// Recent returns the newest entries the actor may delete: their own, or the
// whole household's for admins.
func (b *Bot) Recent(ctx context.Context, actor ledger.Member, n int) ([]DeleteCandidate, error) {
	f := ledger.Filter{Limit: n, ByEntryTime: true}
	if !actor.IsAdmin() {
		f.MemberID = actor.ID
	}
	txs, err := b.svc.Transactions(ctx, actor, f)
	if err != nil {
		return nil, err
	}
	h, err := b.svc.Household(ctx, actor)
	if err != nil {
		return nil, err
	}
	names, err := b.categoryNames(ctx, actor)
	if err != nil {
		return nil, err
	}
	out := make([]DeleteCandidate, len(txs))
	for i, t := range txs {
		out[i] = DeleteCandidate{ID: t.ID, Label: shortLabel(t, names, h.Currency)}
	}
	return out, nil
}

// Describe returns the short label of one entry the actor can see.
func (b *Bot) Describe(ctx context.Context, actor ledger.Member, id string) (string, error) {
	t, err := b.svc.GetTransaction(ctx, actor, id)
	if err != nil {
		return "", err
	}
	return b.labelFor(ctx, actor, t)
}

// Delete soft-deletes an entry.
func (b *Bot) Delete(ctx context.Context, actor ledger.Member, id string) (Reply, error) {
	t, err := b.svc.DeleteTransaction(ctx, actor, id)
	if err != nil {
		return Reply{}, err
	}
	l, err := b.labelFor(ctx, actor, t)
	if err != nil {
		return Reply{}, err
	}
	return Reply{Title: "Deleted", Text: l, Tone: ToneDanger}, nil
}

// Restore brings back a deleted entry.
func (b *Bot) Restore(ctx context.Context, actor ledger.Member, id string) (Reply, error) {
	t, err := b.svc.RestoreTransaction(ctx, actor, id)
	if err != nil {
		return Reply{}, err
	}
	l, err := b.labelFor(ctx, actor, t)
	if err != nil {
		return Reply{}, err
	}
	return Reply{Title: "Restored", Text: l, Tone: ToneSuccess}, nil
}

// Undo deletes the actor's most recently entered entry.
func (b *Bot) Undo(ctx context.Context, actor ledger.Member) (string, Reply, error) {
	t, err := b.svc.Undo(ctx, actor)
	if errors.Is(err, ledger.ErrNotFound) {
		return "", Reply{Title: "Nothing to undo", Text: "You have no entries left to remove."}, nil
	}
	if err != nil {
		return "", Reply{}, err
	}
	l, err := b.labelFor(ctx, actor, t)
	if err != nil {
		return "", Reply{}, err
	}
	return t.ID, Reply{Title: "Removed your last entry", Text: l, Tone: ToneDanger}, nil
}

// Categories returns the actor's categories of a kind whose names contain
// query (case-insensitive), for autocomplete.
func (b *Bot) Categories(ctx context.Context, actor ledger.Member, kind ledger.Kind, query string) ([]ledger.Category, error) {
	cats, err := b.svc.Categories(ctx, actor)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []ledger.Category
	for _, c := range cats {
		if (kind == "" || c.Kind == kind) && strings.Contains(strings.ToLower(c.Name), q) {
			out = append(out, c)
		}
	}
	return out, nil
}

// ErrorReply turns an error into something to show the person. ok is false
// for unexpected errors, which the caller should log.
func ErrorReply(err error) (r Reply, ok bool) {
	var ve *ledger.ValidationError
	switch {
	case errors.As(err, &ve):
		return Reply{Title: "Couldn't do that", Text: ve.Message, Tone: ToneDanger}, true
	case errors.Is(err, ErrNotLinked):
		return Reply{Title: "Link your account first", Tone: ToneNeutral,
			Text: "In the web app, open your account, choose **Link Discord** and type the code here with /link."}, true
	case errors.Is(err, ledger.ErrNotFound):
		return Reply{Title: "Not found", Text: "That entry no longer exists.", Tone: ToneDanger}, true
	case errors.Is(err, ledger.ErrForbidden):
		return Reply{Title: "Not yours", Text: "You can only change your own entries.", Tone: ToneDanger}, true
	default:
		return Reply{Title: "Something went wrong", Text: "Please try again in a moment.", Tone: ToneDanger}, false
	}
}

// ---- helpers ----------------------------------------------------------------

func (b *Bot) findCategory(ctx context.Context, actor ledger.Member, kind ledger.Kind, text string) (ledger.Category, error) {
	cats, err := b.Categories(ctx, actor, kind, "")
	if err != nil {
		return ledger.Category{}, err
	}
	text = strings.TrimSpace(text)
	for _, c := range cats {
		if c.ID == text || strings.EqualFold(c.Name, text) {
			return c, nil
		}
	}
	names := make([]string, len(cats))
	for i, c := range cats {
		names[i] = c.Name
	}
	if text == "" {
		return ledger.Category{}, &ledger.ValidationError{Field: "category", Message: "choose a category: " + strings.Join(names, ", ")}
	}
	return ledger.Category{}, &ledger.ValidationError{Field: "category",
		Message: fmt.Sprintf("no %s category %q; choose one of: %s", kind, text, strings.Join(names, ", "))}
}

func (b *Bot) resolveDate(ctx context.Context, actor ledger.Member, text string) (string, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" || text == "today" {
		return "", nil // the service uses today in the household's timezone
	}
	if text == "yesterday" {
		sum, err := b.svc.Summary(ctx, actor, "day", "")
		if err != nil {
			return "", err
		}
		d, _ := time.Parse(ledger.DateLayout, sum.From)
		return d.AddDate(0, 0, -1).Format(ledger.DateLayout), nil
	}
	if _, err := time.Parse(ledger.DateLayout, text); err != nil {
		return "", &ledger.ValidationError{Field: "date", Message: "use YYYY-MM-DD, today or yesterday"}
	}
	return text, nil
}

func (b *Bot) categoryNames(ctx context.Context, actor ledger.Member) (map[string]string, error) {
	cats, err := b.svc.Categories(ctx, actor)
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(cats))
	for _, c := range cats {
		m[c.ID] = c.Name
	}
	return m, nil
}

func (b *Bot) memberNames(ctx context.Context, actor ledger.Member) (map[string]string, error) {
	ms, err := b.svc.Members(ctx, actor)
	if err != nil {
		return nil, err
	}
	m := make(map[string]string, len(ms))
	for _, x := range ms {
		m[x.ID] = x.Name
	}
	return m, nil
}

func (b *Bot) labelFor(ctx context.Context, actor ledger.Member, t ledger.Transaction) (string, error) {
	h, err := b.svc.Household(ctx, actor)
	if err != nil {
		return "", err
	}
	names, err := b.categoryNames(ctx, actor)
	if err != nil {
		return "", err
	}
	return shortLabel(t, names, h.Currency), nil
}

func signed(t ledger.Transaction, currency string) string {
	if t.Kind == ledger.KindIncome {
		return "+" + money.Format(t.Amount, currency)
	}
	return money.Format(-t.Amount, currency)
}

func label(t ledger.Transaction, names map[string]string) string {
	if t.Note != "" {
		return t.Note
	}
	return names[t.CategoryID]
}

// shortLabel is like "Lunch · −$45.00 · 30 Nov", short enough for a button.
func shortLabel(t ledger.Transaction, names map[string]string, currency string) string {
	l := fmt.Sprintf("%s · %s · %s", label(t, names), signed(t, currency), prettyDate(t.OccurredOn))
	if r := []rune(l); len(r) > 80 {
		l = string(r[:79]) + "…"
	}
	return l
}

func describeLine(t ledger.Transaction, who, today string) string {
	when := prettyDate(t.OccurredOn)
	if t.OccurredOn == today {
		when = "today"
	}
	if t.Note != "" {
		return fmt.Sprintf("“%s” · %s · by %s", t.Note, when, who)
	}
	return fmt.Sprintf("%s · by %s", when, who)
}

func summaryFields(s ledger.Summary, currency string) []Field {
	return []Field{
		{Name: "Income", Value: "+" + money.Format(s.Income, currency), Inline: true},
		{Name: "Expense", Value: money.Format(-s.Expense, currency), Inline: true},
		{Name: "Balance", Value: money.Format(s.Balance, currency), Inline: true},
	}
}

func toneFor(k ledger.Kind) Tone {
	if k == ledger.KindIncome {
		return ToneIncome
	}
	return ToneExpense
}

func prettyDate(d string) string {
	t, err := time.Parse(ledger.DateLayout, d)
	if err != nil {
		return d
	}
	return t.Format("Mon 2 Jan")
}

func prettyMonth(firstDay string) string {
	t, err := time.Parse(ledger.DateLayout, firstDay)
	if err != nil {
		return firstDay
	}
	return t.Format("January 2006")
}
