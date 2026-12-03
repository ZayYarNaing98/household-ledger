package ledger_test

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/internal/store/storetest"
)

// newService returns a Service on a fresh database (see storetest) with the
// clock fixed at 2026-11-30 10:00 UTC.
func newService(t *testing.T) *ledger.Service {
	t.Helper()
	svc := ledger.NewService(store.New(storetest.Open(t)))
	svc.SetClock(func() time.Time { return time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC) })
	return svc
}

// household creates a household and returns its admin, with a random username.
func household(t *testing.T, svc *ledger.Service, tz string) ledger.Member {
	t.Helper()
	_, admin, err := svc.CreateHousehold(context.Background(), ledger.NewHousehold{
		HouseholdName: "Home", Timezone: tz,
		Name: "Alex", Username: "u" + rand.Text(), Password: "long enough pw",
	})
	if err != nil {
		t.Fatal(err)
	}
	return admin
}

func categoryID(t *testing.T, svc *ledger.Service, actor ledger.Member, name string, kind ledger.Kind) string {
	t.Helper()
	cats, err := svc.Categories(context.Background(), actor)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cats {
		if c.Name == name && c.Kind == kind {
			return c.ID
		}
	}
	t.Fatalf("no %s category %q", kind, name)
	return ""
}

func TestAddTransactionValidation(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	admin := household(t, svc, "UTC")
	food := categoryID(t, svc, admin, "Food", ledger.KindExpense)
	salary := categoryID(t, svc, admin, "Salary", ledger.KindIncome)

	tests := []struct {
		name      string
		in        ledger.NewTransaction
		wantField string // "" means success
	}{
		{"ok, kind from category", ledger.NewTransaction{Amount: 4500, CategoryID: food}, ""},
		{"zero amount", ledger.NewTransaction{Amount: 0, CategoryID: food}, "amount"},
		{"negative amount", ledger.NewTransaction{Amount: -1, CategoryID: food}, "amount"},
		{"missing category", ledger.NewTransaction{Amount: 100}, "category_id"},
		{"unknown category", ledger.NewTransaction{Amount: 100, CategoryID: "cat_nope"}, "category_id"},
		{"kind mismatch", ledger.NewTransaction{Kind: ledger.KindExpense, Amount: 100, CategoryID: salary}, "category_id"},
		{"bad date", ledger.NewTransaction{Amount: 100, CategoryID: food, OccurredOn: "30/11/2026"}, "occurred_on"},
		{"bad source", ledger.NewTransaction{Amount: 100, CategoryID: food, Source: "fax"}, "source"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.AddTransaction(ctx, admin, tt.in)
			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			var ve *ledger.ValidationError
			if !errors.As(err, &ve) || ve.Field != tt.wantField {
				t.Fatalf("want validation error on %q, got %v", tt.wantField, err)
			}
		})
	}
}

func TestTodayUsesHouseholdTimezone(t *testing.T) {
	svc := newService(t)
	// 11:30 UTC on 30 Nov is 00:30 on 1 Dec in Auckland (UTC+13 in summer).
	svc.SetClock(func() time.Time { return time.Date(2026, 11, 30, 11, 30, 0, 0, time.UTC) })
	admin := household(t, svc, "Pacific/Auckland")
	food := categoryID(t, svc, admin, "Food", ledger.KindExpense)

	tx, err := svc.AddTransaction(context.Background(), admin, ledger.NewTransaction{Amount: 100, CategoryID: food})
	if err != nil {
		t.Fatal(err)
	}
	if tx.OccurredOn != "2026-12-01" {
		t.Fatalf("occurred_on = %s, want 2026-12-01", tx.OccurredOn)
	}
}

func TestSummaryAndCategoryTotals(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	admin := household(t, svc, "UTC")
	food := categoryID(t, svc, admin, "Food", ledger.KindExpense)
	bills := categoryID(t, svc, admin, "Bills", ledger.KindExpense)
	salary := categoryID(t, svc, admin, "Salary", ledger.KindIncome)

	add := func(cat string, amount int64, date string) ledger.Transaction {
		tx, err := svc.AddTransaction(ctx, admin, ledger.NewTransaction{Amount: amount, CategoryID: cat, OccurredOn: date})
		if err != nil {
			t.Fatal(err)
		}
		return tx
	}
	add(salary, 350000, "2026-11-28")
	add(food, 4500, "2026-11-30")
	add(food, 8640, "2026-11-29")
	add(bills, 7200, "2026-11-29")
	add(food, 999, "2026-10-31") // previous month, excluded
	gone := add(bills, 5000, "2026-11-30")
	if _, err := svc.DeleteTransaction(ctx, admin, gone.ID); err != nil {
		t.Fatal(err)
	}

	month, err := svc.Summary(ctx, admin, "month", "2026-11")
	if err != nil {
		t.Fatal(err)
	}
	want := ledger.Summary{From: "2026-11-01", To: "2026-11-30", Income: 350000, Expense: 20340, Balance: 329660, Currency: "USD"}
	if month != want {
		t.Fatalf("month summary = %+v, want %+v", month, want)
	}

	day, err := svc.Summary(ctx, admin, "day", "") // today = 2026-11-30
	if err != nil {
		t.Fatal(err)
	}
	if day.Expense != 4500 || day.Income != 0 {
		t.Fatalf("day summary = %+v", day)
	}

	totals, err := svc.CategoryTotals(ctx, admin, "2026-11", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(totals) != 2 || totals[0].Name != "Food" || totals[0].Total != 13140 || totals[0].Count != 2 ||
		totals[1].Name != "Bills" || totals[1].Total != 7200 {
		t.Fatalf("category totals = %+v", totals)
	}
}

func TestPermissions(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	admin := household(t, svc, "UTC")
	sam, err := svc.AddMember(ctx, ledger.NewMember{HouseholdID: admin.HouseholdID, Name: "Sam", Username: "sam", Password: "long enough pw"})
	if err != nil {
		t.Fatal(err)
	}
	jo, err := svc.AddMember(ctx, ledger.NewMember{HouseholdID: admin.HouseholdID, Name: "Jo", Username: "jo.", Password: "long enough pw"})
	if err != nil {
		t.Fatal(err)
	}
	stranger := household(t, svc, "UTC") // admin of a different household
	food := categoryID(t, svc, admin, "Food", ledger.KindExpense)

	samsTx, err := svc.AddTransaction(ctx, sam, ledger.NewTransaction{Amount: 2000, CategoryID: food})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.DeleteTransaction(ctx, jo, samsTx.ID); !errors.Is(err, ledger.ErrForbidden) {
		t.Errorf("other member delete: got %v, want ErrForbidden", err)
	}
	if _, err := svc.DeleteTransaction(ctx, stranger, samsTx.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("other household delete: got %v, want ErrNotFound", err)
	}
	if _, err := svc.GetTransaction(ctx, stranger, samsTx.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("other household read: got %v, want ErrNotFound", err)
	}
	if _, err := svc.AddTransaction(ctx, stranger, ledger.NewTransaction{Amount: 1, CategoryID: food}); err == nil {
		t.Error("other household could use this household's category")
	}
	if _, err := svc.DeleteTransaction(ctx, admin, samsTx.ID); err != nil {
		t.Errorf("admin delete: %v", err)
	}
	if _, err := svc.RestoreTransaction(ctx, sam, samsTx.ID); err != nil {
		t.Errorf("owner restore: %v", err)
	}
}

func TestUndoRemovesLatestEntered(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	admin := household(t, svc, "UTC")
	food := categoryID(t, svc, admin, "Food", ledger.KindExpense)

	if _, err := svc.Undo(ctx, admin); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("undo with nothing: %v", err)
	}
	// Each entry must be recorded at a later moment, as in real use.
	clock := time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)
	svc.SetClock(func() time.Time { clock = clock.Add(time.Second); return clock })
	first, _ := svc.AddTransaction(ctx, admin, ledger.NewTransaction{Amount: 100, CategoryID: food, OccurredOn: "2026-11-30"})
	// Entered later but dated earlier: undo must still pick this one.
	second, _ := svc.AddTransaction(ctx, admin, ledger.NewTransaction{Amount: 200, CategoryID: food, OccurredOn: "2026-11-01"})

	undone, err := svc.Undo(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if undone.ID != second.ID {
		t.Fatalf("undo removed %s, want %s (first was %s)", undone.ID, second.ID, first.ID)
	}
}
