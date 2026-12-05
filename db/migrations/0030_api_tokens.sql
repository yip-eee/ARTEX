-- Long-lived, revocable API tokens for the MCP connector.
--
-- A console session JWT expires with the login, so a Claude Code MCP connector
-- configured with one stops working and has to be re-added. An API token is a
-- 256-bit random secret the operator creates once in the console: it is shown
-- once, stored only as a SHA-256 hash, never expires on its own, and is revoked
-- by deleting/flagging its row. The MCP endpoint accepts it; no other route
-- does (the token is scoped to the connector), so a leaked token cannot drive
-- the rest of the console API.
--
-- The secret is high-entropy random, so a fast hash (SHA-256) is correct here;
-- bcrypt exists to slow brute force against low-entropy passwords, which does
-- not apply to a 256-bit token.

CREATE TABLE IF NOT EXISTS api_tokens (
    id            BIGSERIAL PRIMARY KEY,
    name          TEXT NOT NULL DEFAULT '',
    -- SHA-256 (hex) of the token secret. The secret itself is never stored.
    token_hash    TEXT NOT NULL,
    -- First characters of the token, for display only (e.g. "artex_pat_AbCd…");
    -- never enough to reconstruct the secret.
    token_prefix  TEXT NOT NULL DEFAULT '',
    -- Fixed to the MCP connector for now; the column lets later scopes be added
    -- without another table. Named CHECK so a later migration can ALTER it.
    scope         TEXT NOT NULL DEFAULT 'mcp'
                  CONSTRAINT api_tokens_scope_valid CHECK (scope IN ('mcp')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at  TIMESTAMPTZ,
    revoked_at    TIMESTAMPTZ
);

-- Hash lookup on verify must be unique and fast.
CREATE UNIQUE INDEX IF NOT EXISTS uq_api_tokens_hash ON api_tokens(token_hash);
