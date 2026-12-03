// Package store implements ledger.Store with SQL that runs on both SQLite and
// PostgreSQL.
//
// The SQL lives here once and talks to a small DB interface. The sqlite and
// postgres sub-packages each open one, sharing the code in sqldb.
package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// ErrUnique matches (with errors.Is) an error from breaking a UNIQUE constraint.
var ErrUnique = errors.New("unique constraint violation")

// Runner runs SQL. Arguments are bound to ? placeholders in order.
//
// To keep the SQL portable, callers only pass string and int64 arguments and
// never nil. Optional text is written as an empty string and
// turned into NULL in the SQL:
//
//	INSERT INTO t (note) VALUES (NULLIF(?, ''))
type Runner interface {
	// Exec runs a statement and returns the number of rows it changed.
	Exec(ctx context.Context, query string, args ...any) (int64, error)
	// Query runs a statement and returns its rows as column-name maps.
	Query(ctx context.Context, query string, args ...any) ([]Row, error)
}

// DB is a database that can also group statements in a transaction.
type DB interface {
	Runner
	// Tx commits if fn returns nil and rolls back otherwise. fn must only use
	// the Runner it is given.
	Tx(ctx context.Context, fn func(Runner) error) error
}

// Row is one result row keyed by column name. Values are whatever the driver
// produced: string, int64, float64, []byte or nil. (PostgreSQL returns SUM of a
// BIGINT as numeric, which arrives as a string.)
type Row map[string]any

// String returns a column as text; NULL becomes "".
func (r Row) String(col string) string {
	switch v := r[col].(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	default:
		return fmt.Sprint(v)
	}
}

// Int returns a column as int64; NULL becomes 0.
func (r Row) Int(col string) (int64, error) {
	switch v := r[col].(type) {
	case nil:
		return 0, nil
	case int64:
		return v, nil
	case int:
		return int64(v), nil
	case float64:
		return int64(v), nil
	case string:
		return strconv.ParseInt(v, 10, 64)
	case []byte:
		return strconv.ParseInt(string(v), 10, 64)
	default:
		return 0, fmt.Errorf("column %s: unexpected type %T", col, v)
	}
}

// timeLayout is fixed-width so text order equals time order in SQL.
const timeLayout = "2006-01-02T15:04:05.000000Z"

func formatTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) (time.Time, error) {
	for _, layout := range []string{timeLayout, time.RFC3339Nano, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognised time %q", s)
}
