-- +goose Up
-- Local accounts: email and password sign-in for installs without an
-- identity provider, or alongside one.

ALTER TABLE users
    ADD COLUMN password_hash       text,
    ADD COLUMN password_changed_at timestamptz;

-- One-time links that let a user set a password: an invite from an admin or
-- a reset the user requested. Only the SHA-256 of the token is stored.
CREATE TABLE password_tokens (
    token_hash bytea       PRIMARY KEY,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    purpose    text        NOT NULL CHECK (purpose IN ('invite', 'reset')),
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX password_tokens_user_idx ON password_tokens (user_id);

-- Failed password sign-ins, for rate limiting. Keys are "email:<address>"
-- and "ip:<address>"; rows older than the window are deleted.
CREATE TABLE login_failures (
    key text        NOT NULL,
    at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX login_failures_key_idx ON login_failures (key, at);

-- +goose Down
DROP TABLE login_failures;
DROP TABLE password_tokens;
ALTER TABLE users DROP COLUMN password_changed_at, DROP COLUMN password_hash;
