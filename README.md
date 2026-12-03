# Household Ledger

A small, open-source app for recording a family's daily income and expenses. A Go HTTP server stores data in [PostgreSQL](https://www.postgresql.org/) (or a local SQLite file) and exposes a JSON API for the web UI and scripts.

Status: early but usable: web UI with sign-in, REST API, PostgreSQL and SQLite storage, and an admin CLI (see [Roadmap](#roadmap)).

## Features

- Income and expense entries with categories, notes and dates
- Daily and monthly summaries, and totals per category
- One ledger per household, shared by its members, fully separated from other households
- Soft delete with restore and undo
- Amounts stored as integers in the smallest currency unit, so sums never round
- "Today" follows each household's timezone

## Quick start

Requires Docker with Compose, and `make`.

```sh
git clone https://github.com/ZayYarNaing98/household-ledger.git
cd household-ledger
cp .env.example .env               # then set POSTGRES_PASSWORD in .env

make up                            # then open http://localhost:8080
```

Choose **Create an account** on the sign-in page. Each new account gets its own household, with you as its admin.

`make down` stops the app and PostgreSQL and keeps the data. After changing code, run `make up` again to rebuild and restart.

The web UI shows monthly totals, entries by day, a full calendar, quick add, spending by category, delete with undo, and light, dark and system themes. It is plain HTML, CSS and JavaScript in `web/static`, embedded in the binary, with no build step.

Scripts can use the same API by signing in and keeping the session cookie:

```sh
curl -s -c cookies.txt localhost:8080/api/v1/login -d '{"username": "alex", "password": "..."}'
curl -s -b cookies.txt localhost:8080/api/v1/categories

curl -s -b cookies.txt localhost:8080/api/v1/transactions \
  -d '{"amount": 4500, "category_id": "cat_...", "note": "Lunch"}'

curl -s -b cookies.txt "localhost:8080/api/v1/summary?period=month"
```

To add a person to your household, open your account (your username, top right) and choose **Create invite code**. They enter it when creating their account. Without a code, a new account always gets its own household. You can also add someone from the command line: `docker compose run --rm -it --entrypoint hlctl app add-member -household hh_... -name Sam` (asks for Sam's password). Reset a forgotten password: `docker compose run --rm -it --entrypoint hlctl app set-password -username sam`.

## Hosting

The same setup can run on any machine that stays on. Access from other devices, HTTPS and backups: [docs/deploy.md](docs/deploy.md).

To run without Docker, use Go 1.27 or later: `go run ./cmd/hlctl init -name Home -admin Alex`, then `go run ./cmd/server`. This uses a SQLite file, `./data/ledger.db`, unless `STORE=postgres` and `DATABASE_URL` are set in the environment.

## API

`/api/v1` endpoints need the session cookie from signing in or registering. Amounts are integers in minor units (4500 = 45.00).

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/healthz` | liveness check (no auth) |
| POST | `/api/v1/register` | `{"name", "household_name", "username", "password"}`, optional `currency`, `timezone` → creates an account with its own household and sets the session cookie |
| POST | `/api/v1/join` | `{"invite_code", "name", "username", "password"}` → creates an account in the household that made the code and sets the session cookie |
| POST | `/api/v1/invites` | admins only: a one-time invite code, valid for 7 days; replaces the earlier one |
| POST | `/api/v1/login` | `{"username", "password"}` → sets the session cookie |
| POST | `/api/v1/logout` | ends this browser's session |
| POST | `/api/v1/password` | `{"current_password", "new_password"}`; signs out other devices |
| GET | `/api/v1/me` | you, your household and its members |
| GET, POST | `/api/v1/categories` | list or create categories |
| GET | `/api/v1/transactions?month=2026-11&kind=expense&category_id=&member_id=&limit=` | list, newest first |
| POST | `/api/v1/transactions` | create: `amount`, `category_id`, optional `note`, `occurred_on`, `source` |
| GET, PATCH, DELETE | `/api/v1/transactions/{id}` | read, change or soft-delete one entry |
| POST | `/api/v1/transactions/{id}/restore` | bring back a deleted entry |
| POST | `/api/v1/undo` | delete your most recently entered entry |
| GET | `/api/v1/summary?period=day\|month&date=2026-11-30` | income, expense and balance |
| GET | `/api/v1/summary/categories?month=2026-11&kind=expense` | totals per category |

Errors always look like `{"error": {"code": "validation", "message": "amount: must be greater than 0 ...", "field": "amount"}}`.

### Sign-in security

- Passwords are hashed with argon2id. Sessions last 30 days in an `HttpOnly`, `SameSite=Lax` cookie (also `Secure` over HTTPS), and only a hash of each session is stored.
- Cross-site POST, PATCH and DELETE requests are rejected with Go's `http.CrossOriginProtection`.
- Failed sign-ins are limited to 5 per username and 20 per IP every 15 minutes. Sign-ups are limited to 20 attempts per IP every hour. Sign-in errors never say whether the username or the password was wrong.

### Who can do what

- Every request acts inside the caller's own household. Entries in other households return `404`, as if they did not exist.
- Members can edit and delete their own entries. Admins can edit and delete any entry in their household; others get `403`.

## Project layout

```text
cmd/server         HTTP server
cmd/hlctl          admin CLI: init, add-member, set-password, migrate
internal/ledger    domain types and business rules (no HTTP or SQL)
internal/store     SQL implementation of ledger.Store, migration runner
  sqlite/          local SQLite adapter (pure Go)
  postgres/        PostgreSQL adapter (pgx)
  sqldb/           database/sql code both adapters share
  storetest/       throwaway databases for tests
internal/httpapi   JSON handlers, auth and logging middleware
internal/config    environment variables
web/static         browser UI (HTML, CSS, JS), embedded with go:embed
migrations         numbered .sql files, embedded in the binaries
```

`ledger.Service` holds every rule, and the API calls it. Storage sits behind the `ledger.Store` interface, and the SQL is written once for both SQLite and PostgreSQL.

## Development

```sh
make test    # go test -race ./...
make lint    # go vet + staticcheck
make build   # bin/server and bin/hlctl
```

## Roadmap

1. Setup: repo, CI, first migration ✅
2. Core API: service, SQLite and PostgreSQL stores, REST endpoints, tests ✅
3. Web UI: embedded dashboard, light, dark and system themes ✅
4. Username and password sign-in, free hosting guide ✅
5. Public v0.1: CSV export, budgets, release

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Issues labelled `good first issue` are a good place to start.

## License

[MIT](LICENSE)
