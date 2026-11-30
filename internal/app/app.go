// Package app wires configuration to a database, shared by cmd/server and
// cmd/hlctl so both open storage the same way.
package app

import (
	"context"
	"fmt"

	"github.com/ZayYarNaing98/household-ledger/internal/config"
	"github.com/ZayYarNaing98/household-ledger/internal/store"
	"github.com/ZayYarNaing98/household-ledger/internal/store/d1"
	"github.com/ZayYarNaing98/household-ledger/internal/store/sqlite"
	"github.com/ZayYarNaing98/household-ledger/migrations"
)

// OpenDB returns the database selected by cfg.Store and a function to close it.
func OpenDB(cfg config.Config) (store.DB, func() error, error) {
	switch cfg.Store {
	case "d1":
		return d1.New(cfg.CFAccountID, cfg.CFD1DatabaseID, cfg.CFAPIToken), func() error { return nil }, nil
	default:
		db, err := sqlite.Open(cfg.SQLitePath)
		if err != nil {
			return nil, nil, err
		}
		return db, db.Close, nil
	}
}

// Migrate applies pending schema migrations to db.
func Migrate(ctx context.Context, db store.DB) ([]string, error) {
	applied, err := store.Migrate(ctx, db, migrations.FS)
	if err != nil {
		return applied, fmt.Errorf("migrate: %w", err)
	}
	return applied, nil
}
