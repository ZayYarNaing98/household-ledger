// Package storetest opens throwaway databases for tests: in-memory SQLite by
// default, or PostgreSQL when TEST_DATABASE_URL is set.
package storetest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/internal/store/postgres"
	"github.com/ZayYarNaing98/household-ledger/internal/store/sqlite"
	"github.com/ZayYarNaing98/household-ledger/migrations"
)

// Open returns a database with every migration applied.
func Open(t *testing.T) store.DB {
	t.Helper()
	db := OpenEmpty(t)
	if _, err := store.Migrate(context.Background(), db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return db
}

// OpenEmpty returns a database without tables. On PostgreSQL each call gets
// its own schema, dropped when the test ends, so tests can run in parallel.
func OpenEmpty(t *testing.T) store.DB {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		db, err := sqlite.Open(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}

	ctx := context.Background()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal("TEST_DATABASE_URL must be a postgres:// URL")
	}
	admin, err := postgres.Open(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	schema := "test_" + strings.ToLower(rand.Text())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
	})

	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := postgres.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
