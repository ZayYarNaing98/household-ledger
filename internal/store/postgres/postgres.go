// Package postgres opens a PostgreSQL database as a store.DB. It uses pgx,
// a pure-Go driver.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/ZayYarNaing98/household-ledger/internal/store/sqldb"
)

// Open connects to the database at url, for example
// "postgres://user:password@localhost:5432/ledger?sslmode=disable".
// Parts missing from url come from PGPASSWORD and the other PG* variables.
func Open(ctx context.Context, url string) (*sqldb.DB, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL: %w", err)
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("open postgres: %w", err)
	}
	return sqldb.New(db, sqldb.Dialect{Query: numberPlaceholders, Arg: cleanText, IsUnique: isUnique}), nil
}

// numberPlaceholders turns each ? into $1, $2, ... and leaves ? inside
// 'string literals' alone.
func numberPlaceholders(query string) string {
	var b strings.Builder
	n, quoted := 0, false
	for _, r := range query {
		switch {
		case r == '\'':
			quoted = !quoted
		case r == '?' && !quoted:
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// cleanText replaces what PostgreSQL text cannot hold (NUL and invalid UTF-8)
// with U+FFFD, so odd input is stored or not found instead of failing.
func cleanText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "�"), "\x00", "�")
}

func isUnique(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" // unique_violation
}
