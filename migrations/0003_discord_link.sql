-- One-time codes for linking a Discord account to a member.
-- The web UI shows a code; the person types /link code:XXXX in Discord.
-- Only a hash of the code is stored, and it expires after a few minutes.
CREATE TABLE discord_link_codes (
  code_hash  TEXT PRIMARY KEY,
  member_id  TEXT NOT NULL REFERENCES members(id),
  expires_at TEXT NOT NULL
);

CREATE INDEX idx_discord_link_codes_member ON discord_link_codes (member_id);
