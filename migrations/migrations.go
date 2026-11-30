// Package migrations embeds the SQL schema files so the binary can apply them
// to SQLite or Cloudflare D1 without shipping the .sql files separately.
package migrations

import "embed"

// FS holds every numbered migration (0001_init.sql, 0002_...). They are
// applied in file-name order.
//
//go:embed *.sql
var FS embed.FS
