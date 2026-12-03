-- API tokens were replaced by username and password sign-in, so forget them.
-- The column stays unused: it is UNIQUE, and SQLite can only drop such a
-- column by rebuilding the table.
UPDATE members SET api_token_hash = NULL;
