package store_test

import (
	"context"
	"testing"

	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/internal/store/sqlite"
	"github.com/ZayYarNaing98/household-ledger/migrations"
)

func TestSplitStatements(t *testing.T) {
	sql := `-- header comment
CREATE TABLE a (id TEXT); -- trailing
CREATE TABLE b (
  id TEXT -- inline
);
`
	got := store.SplitStatements(sql)
	if len(got) != 2 {
		t.Fatalf("got %d statements: %q", len(got), got)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	first, err := store.Migrate(ctx, db, migrations.FS)
	if err != nil || len(first) == 0 {
		t.Fatalf("first run: applied %v, err %v", first, err)
	}
	second, err := store.Migrate(ctx, db, migrations.FS)
	if err != nil || len(second) != 0 {
		t.Fatalf("second run: applied %v, err %v", second, err)
	}
}
