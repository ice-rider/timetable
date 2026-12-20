-- +goose Up
-- Dedicated MCP account metadata survives revocation. A rotation replaces only
-- this account's credential; operator actions are separately audited.
CREATE TABLE mcp_agent_credentials (
    user_id bigint PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    token_hash bytea UNIQUE,
    issued_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    revoked_at timestamptz,
    CHECK (token_hash IS NULL OR octet_length(token_hash) = 32),
    CHECK (expires_at > issued_at AND expires_at-issued_at <= interval '2160 hours'),
    CHECK ((token_hash IS NULL) = (revoked_at IS NOT NULL))
);

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM mcp_agent_credentials) THEN
        RAISE EXCEPTION 'cannot remove MCP credential metadata while dedicated accounts exist';
    END IF;
END
$$;
-- +goose StatementEnd
DROP TABLE mcp_agent_credentials;
