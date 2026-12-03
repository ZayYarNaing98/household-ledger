-- One invite code per household, for joining it when signing up. A new code
-- replaces the old one. Only a hash is stored, and the row is deleted on use.
CREATE TABLE invites (
  household_id TEXT PRIMARY KEY REFERENCES households(id),
  code_hash    TEXT NOT NULL UNIQUE,
  expires_at   TEXT NOT NULL
);
