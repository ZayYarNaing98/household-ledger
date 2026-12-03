-- Households, members, categories and transactions.
-- Every row that belongs to a family carries household_id, and every query filters on it.
-- amount is BIGINT because INTEGER is only 32 bits in PostgreSQL. SQLite treats both the same.

CREATE TABLE households (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL,
  currency   TEXT NOT NULL DEFAULT 'USD',
  timezone   TEXT NOT NULL DEFAULT 'UTC',
  created_at TEXT NOT NULL
);

CREATE TABLE members (
  id             TEXT PRIMARY KEY,
  household_id   TEXT NOT NULL REFERENCES households(id),
  name           TEXT NOT NULL,
  role           TEXT NOT NULL DEFAULT 'member' CHECK (role IN ('admin', 'member')),
  discord_id     TEXT UNIQUE,
  api_token_hash TEXT UNIQUE,
  created_at     TEXT NOT NULL
);

CREATE TABLE categories (
  id           TEXT PRIMARY KEY,
  household_id TEXT NOT NULL REFERENCES households(id),
  name         TEXT NOT NULL,
  kind         TEXT NOT NULL CHECK (kind IN ('income', 'expense')),
  icon         TEXT,
  color        TEXT,
  UNIQUE (household_id, name, kind)
);

CREATE TABLE transactions (
  id           TEXT PRIMARY KEY,
  household_id TEXT NOT NULL REFERENCES households(id),
  member_id    TEXT REFERENCES members(id),
  category_id  TEXT NOT NULL REFERENCES categories(id),
  kind         TEXT NOT NULL CHECK (kind IN ('income', 'expense')),
  amount       BIGINT NOT NULL CHECK (amount > 0),
  note         TEXT,
  occurred_on  TEXT NOT NULL,
  source       TEXT NOT NULL DEFAULT 'api',
  created_at   TEXT NOT NULL,
  deleted_at   TEXT
);

CREATE INDEX idx_tx_household_date ON transactions (household_id, occurred_on);
CREATE INDEX idx_tx_member ON transactions (member_id, created_at);
