// Package sqldb implements store.DB on top of database/sql. The sqlite and
// postgres packages open a connection and describe how their database differs.
package sqldb

import (
	"context"
	"database/sql"

	"github.com/ZayYarNaing98/household-ledger/internal/store"
)

// Dialect holds what differs between databases. Nil functions change nothing.
type Dialect struct {
	// Query rewrites a statement's ? placeholders.
	Query func(query string) string
	// Arg converts a text argument before it is bound.
	Arg func(s string) string
	// IsUnique reports whether err is a UNIQUE constraint violation.
	IsUnique func(err error) bool
}

// conn is what *sql.DB and *sql.Tx have in common.
type conn interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// runner runs statements on a pool or inside a transaction.
type runner struct {
	conn    conn
	dialect Dialect
}

// DB is a store.DB backed by a connection pool.
type DB struct {
	runner
	pool *sql.DB
}

var _ store.DB = (*DB)(nil)

// New wraps pool.
func New(pool *sql.DB, d Dialect) *DB {
	return &DB{runner: runner{conn: pool, dialect: d}, pool: pool}
}

// Close closes the pool.
func (d *DB) Close() error { return d.pool.Close() }

// Tx runs fn in a transaction: committed if fn returns nil, else rolled back.
func (d *DB) Tx(ctx context.Context, fn func(store.Runner) error) error {
	tx, err := d.pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() // does nothing after a commit
	if err := fn(runner{conn: tx, dialect: d.dialect}); err != nil {
		return err
	}
	return tx.Commit()
}

// Exec runs a statement and returns the number of changed rows.
func (r runner) Exec(ctx context.Context, query string, args ...any) (int64, error) {
	query, args = r.prepare(query, args)
	res, err := r.conn.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, r.wrap(err)
	}
	return res.RowsAffected()
}

// Query runs a statement and returns every row as a column-name map.
func (r runner) Query(ctx context.Context, query string, args ...any) ([]store.Row, error) {
	query, args = r.prepare(query, args)
	rows, err := r.conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, r.wrap(err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out []store.Row
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		row := make(store.Row, len(cols))
		for i, c := range cols {
			if b, ok := values[i].([]byte); ok {
				values[i] = string(b)
			}
			row[c] = values[i]
		}
		out = append(out, row)
	}
	return out, r.wrap(rows.Err())
}

func (r runner) prepare(query string, args []any) (string, []any) {
	if r.dialect.Query != nil {
		query = r.dialect.Query(query)
	}
	if r.dialect.Arg == nil {
		return query, args
	}
	out := make([]any, len(args))
	for i, a := range args {
		if s, ok := a.(string); ok {
			a = r.dialect.Arg(s)
		}
		out[i] = a
	}
	return query, out
}

// wrap marks unique violations so callers can test for store.ErrUnique.
func (r runner) wrap(err error) error {
	if err != nil && r.dialect.IsUnique != nil && r.dialect.IsUnique(err) {
		return &uniqueError{err}
	}
	return err
}

// uniqueError keeps the driver's message and matches store.ErrUnique.
type uniqueError struct{ error }

func (e *uniqueError) Unwrap() error        { return e.error }
func (e *uniqueError) Is(target error) bool { return target == store.ErrUnique }
