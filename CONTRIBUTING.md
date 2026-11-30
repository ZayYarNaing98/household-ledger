# Contributing

Thanks for helping. This project is also a place to learn Go, so questions in issues and pull requests are welcome.

## Run it locally

```sh
cp .env.example .env
make init NAME=Home ADMIN=You     # asks for a password
make dev
make test
```

## Before you open a pull request

- `gofmt -l .` prints nothing, and `make lint` and `make test` pass.
- New rules go in `internal/ledger` with a table-driven test.
- Any new household-owned query filters on `household_id`, with a test that another household gets `404`.
- Keep pull requests small and focused on one change.

## Where things go

| Change | Package |
| --- | --- |
| A business rule or validation | `internal/ledger` |
| A new query | `internal/store/store.go`, plus a method on `ledger.Store` |
| A schema change | a new `migrations/000N_name.sql`; never edit an applied one |
| A new endpoint | `internal/httpapi` |
| A chat platform (Slack, Telegram, LINE) | `internal/chatops/<platform>` (coming with the Discord adapter) |

## SQL rules

The same SQL runs on SQLite and on D1's REST API, which binds every parameter as text. So:

- Pass only `string` and `int64` arguments, never `nil`. Use `NULLIF(?, '')` for optional text.
- Don't bind `LIMIT`. Format the integer into the query instead.
- Don't put `;` or `--` inside string literals in migrations.
