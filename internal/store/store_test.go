package store_test

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ZayYarNaing98/household-ledger/internal/ledger"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/internal/store/storetest"
)

func TestUniqueViolation(t *testing.T) {
	db := storetest.OpenEmpty(t)
	ctx := context.Background()
	if _, err := db.Exec(ctx, `CREATE TABLE u (name TEXT UNIQUE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO u (name) VALUES (?)`, "a"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO u (name) VALUES (?)`, "a"); !errors.Is(err, store.ErrUnique) {
		t.Fatalf("err = %v, want ErrUnique", err)
	}
}

func TestFailedMigrationIsRolledBack(t *testing.T) {
	db := storetest.OpenEmpty(t)
	ctx := context.Background()
	bad := fstest.MapFS{"0001_bad.sql": {Data: []byte(`CREATE TABLE a (id TEXT); INSERT INTO missing VALUES (1);`)}}
	if _, err := store.Migrate(ctx, db, bad); err == nil {
		t.Fatal("want an error")
	}
	good := fstest.MapFS{"0001_bad.sql": {Data: []byte(`CREATE TABLE a (id TEXT);`)}}
	if applied, err := store.Migrate(ctx, db, good); err != nil || len(applied) != 1 {
		t.Fatalf("after fixing: applied %v, err %v", applied, err)
	}
}

func TestCreateHouseholdIsAllOrNothing(t *testing.T) {
	st := store.New(storetest.Open(t))
	ctx := context.Background()
	create := func(n string) error {
		now := time.Now()
		h := ledger.Household{ID: "hh_" + n, Name: "Home", Currency: "USD", Timezone: "UTC", CreatedAt: now}
		cats := []ledger.Category{{ID: "cat_" + n, HouseholdID: h.ID, Name: "Food", Kind: ledger.KindExpense}}
		admin := ledger.Member{ID: "mem_" + n, HouseholdID: h.ID, Name: "Alex", Role: ledger.RoleAdmin, Username: "alex", CreatedAt: now}
		return st.CreateHousehold(ctx, h, cats, admin, "hash")
	}
	if err := create("1"); err != nil {
		t.Fatal(err)
	}
	if err := create("2"); !errors.Is(err, ledger.ErrUsernameTaken) {
		t.Fatalf("same username: %v, want ErrUsernameTaken", err)
	}
	if _, err := st.GetHousehold(ctx, "hh_2"); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("failed household was kept: %v", err)
	}
}
