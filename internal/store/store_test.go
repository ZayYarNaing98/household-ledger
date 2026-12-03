package store_test

import (
	"context"
	"errors"
	"testing"
	"testing/fstest"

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
