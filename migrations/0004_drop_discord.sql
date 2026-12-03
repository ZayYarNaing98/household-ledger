-- The Discord integration was removed, so its link codes are no longer used.
-- members.discord_id stays as an unused column: it is UNIQUE, and SQLite can
-- only drop such a column by rebuilding the table.
DROP TABLE IF EXISTS discord_link_codes;
