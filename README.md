# Household Ledger

A small, open-source app for recording a family's daily income and expenses. A Go HTTP server stores data in [Cloudflare D1](https://developers.cloudflare.com/d1/) (or a local SQLite file) and exposes a JSON API for the web UI and chat commands.

Status: early. The web UI, the REST API, the D1 and SQLite stores and the admin CLI work. Discord commands are next (see [Roadmap](#roadmap)).

## Features

- Income and expense entries with categories, notes and dates
- Daily and monthly summaries, and totals per category
- One ledger per household, shared by its members, fully separated from other households
- Soft delete with restore and undo
- Amounts stored as integers in the smallest currency unit, so sums never round
- "Today" follows each household's timezone

## Quick start

Requires Go 1.27 or later. No C compiler is needed.

```sh
git clone https://github.com/ZayYarNaing98/household-ledger.git
cd household-ledger
cp .env.example .env

make init NAME=Home ADMIN=Alex     # creates ./data/ledger.db and prints the admin's API token, once
make dev                           # open http://localhost:8080 and paste the token
```

The web UI shows monthly totals, entries by day, quick add, spending by category, delete with undo, and light, dark and system themes. It is plain HTML, CSS and JavaScript in `web/static`, embedded in the binary, with no build step.

Or call the API directly with the token `make init` printed:

```sh
TOKEN=hl_...
curl -s localhost:8080/api/v1/categories -H "Authorization: Bearer $TOKEN"

curl -s localhost:8080/api/v1/transactions -H "Authorization: Bearer $TOKEN" \
  -d '{"amount": 4500, "category_id": "cat_...", "note": "Lunch"}'

curl -s "localhost:8080/api/v1/summary?period=month" -H "Authorization: Bearer $TOKEN"
```

Add another person: `go run ./cmd/hlctl add-member -household hh_... -name Sam`.

## Using Cloudflare D1

1. Create a database in the Cloudflare dashboard (Storage & Databases → D1), or with `npx wrangler d1 create household-ledger`. Copy its ID.
2. Create an API token with only the **D1 Edit** permission (My Profile → API Tokens).
3. In `.env`, set `STORE=d1`, `CF_ACCOUNT_ID`, `CF_D1_DATABASE_ID` and `CF_API_TOKEN`.
4. Run `make init NAME=Home ADMIN=Alex` (it creates the tables first), then `make dev`.

The server reaches D1 through Cloudflare's REST API, so it runs on any host: Fly.io, Render, a home server behind Cloudflare Tunnel, or a container from the included `Dockerfile`.

## API

All `/api/v1` endpoints need `Authorization: Bearer <token>`. Amounts are integers in minor units (4500 = 45.00).

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/healthz` | liveness check (no auth) |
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

### Who can do what

- Every request acts inside the caller's own household. Entries in other households return `404`, as if they did not exist.
- Members can edit and delete their own entries. Admins can edit and delete any entry in their household; others get `403`.

## Project layout

```text
cmd/server         HTTP server
cmd/hlctl          admin CLI: migrate, init, add-member
internal/ledger    domain types and business rules (no HTTP or SQL)
internal/store     SQL implementation of ledger.Store, migration runner
  sqlite/          local SQLite adapter (pure Go)
  d1/              Cloudflare D1 REST API adapter
internal/httpapi   JSON handlers, auth and logging middleware
internal/config    environment variables
web/static         browser UI (HTML, CSS, JS), embedded with go:embed
migrations         numbered .sql files, embedded in the binaries
```

`ledger.Service` holds every rule, and both the API and (soon) chat adapters call it. Storage sits behind the `ledger.Store` interface, and the SQL is written once for both SQLite and D1.

## Development

```sh
make test    # go test -race ./...
make lint    # go vet + staticcheck
make build   # bin/server and bin/hlctl
```

## Roadmap

1. Setup: repo, CI, D1 database, first migration ✅
2. Core API: service, SQLite and D1 stores, REST endpoints, tests ✅
3. Web UI: embedded dashboard, light, dark and system themes ✅
4. Discord: slash commands (`/add`, `/today`, `/month`, `/delete`, `/undo`) with forms and buttons
5. Public v0.1: CSV export, budgets, release

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Issues labelled `good first issue` are a good place to start.

## License

[MIT](LICENSE)
