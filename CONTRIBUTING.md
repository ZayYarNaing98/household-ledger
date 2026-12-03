# Contributing

Thanks for helping. This project is also a place to learn Go, so questions in issues and pull requests are welcome.

## Run it locally

```sh
cp .env.example .env              # then set POSTGRES_PASSWORD in .env
make init NAME=Home ADMIN=You     # asks for a password
make up                           # starts the app; run it again to stop
make test                         # needs Go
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

## SQL rules

The same SQL and migrations run on SQLite and PostgreSQL. So:

- Pass only `string` and `int64` arguments, never `nil`. Use `NULLIF(?, '')` for optional text.
- Write `?` placeholders. The PostgreSQL adapter numbers them.
- Use `BIGINT` for amounts: `INTEGER` is only 32 bits in PostgreSQL.
- Run the tests on both databases. `make test` uses SQLite, and PostgreSQL when `TEST_DATABASE_URL` is set:

  ```sh
  docker run -d --rm --name ledger-test -e POSTGRES_PASSWORD=test -p 127.0.0.1:5433:5432 postgres:17
  TEST_DATABASE_URL='postgres://postgres:test@localhost:5433/postgres?sslmode=disable' make test
  ```
- Don't put `;` or `--` inside string literals in migrations.
