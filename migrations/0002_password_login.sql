-- Username and password sign-in, with server-side sessions.

-- SQLite cannot add a UNIQUE column with ALTER TABLE, so uniqueness comes
-- from an index. NULLs do not clash, so members without a login are fine.
ALTER TABLE members ADD COLUMN username TEXT;
ALTER TABLE members ADD COLUMN password_hash TEXT;
CREATE UNIQUE INDEX idx_members_username ON members (username);

-- A session is created at login and sent to the browser as a cookie.
-- Only the SHA-256 of the session token is stored.
CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY,
  member_id  TEXT NOT NULL REFERENCES members(id),
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL
);

CREATE INDEX idx_sessions_member ON sessions (member_id);
CREATE INDEX idx_sessions_expires ON sessions (expires_at);
