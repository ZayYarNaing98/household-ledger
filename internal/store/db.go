// Package store implements ledger.Store with SQL that runs on both SQLite and
// Cloudflare D1 (which is SQLite underneath).
//
// The two databases are reached very differently (a local file vs an HTTPS
// API), so the SQL lives here once and talks to a small DB interface. The
// sqlite and d1 sub-packages each implement DB.
package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

// DB runs SQL. Arguments are bound to ? placeholders in order.
//
// To stay portable to D1's HTTP API, callers only pass string and int64
// arguments and never nil. Optional text is written as an empty string and
// turned into NULL in the SQL:
//
//	INSERT INTO t (note) VALUES (NULLIF(?, ''))
type DB interface {
	// Exec runs a statement and returns the number of rows it changed.
	Exec(ctx context.Context, query string, args ...any) (int64, error)
	// Query runs a statement and returns its rows as column-name maps.
	Query(ctx context.Context, query string, args ...any) ([]Row, error)
}

// Row is one result row keyed by column name. Values are whatever the driver
// produced: string, int64, float64, json.Number, []byte or nil.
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
	case json.Number:
		return v.Int64()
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
