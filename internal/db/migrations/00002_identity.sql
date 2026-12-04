-- +goose Up
-- Users, groups, sessions and API tokens (ADR 0003).

CREATE TABLE users (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    email         text        NOT NULL,
    display_name  text        NOT NULL,
    global_role   text        NOT NULL DEFAULT 'member' CHECK (global_role IN ('admin', 'member', 'guest')),
    status        text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    last_login_at timestamptz
);
CREATE UNIQUE INDEX users_email_idx ON users (lower(email));

-- Links an IdP subject to a user. One user can sign in through several providers.
CREATE TABLE user_identities (
    provider   text        NOT NULL,
    subject    text        NOT NULL,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, subject)
);
CREATE INDEX user_identities_user_idx ON user_identities (user_id);

CREATE TABLE groups (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX groups_name_idx ON groups (lower(name));

-- source = 'idp' rows are replaced on every login from the IdP's group claim;
-- source = 'local' rows are managed in ProWiki.
CREATE TABLE group_members (
    group_id   uuid        NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    source     text        NOT NULL CHECK (source IN ('local', 'idp')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (group_id, user_id, source)
);
CREATE INDEX group_members_user_idx ON group_members (user_id);

-- Maps an IdP group (Entra group object id, Keycloak group path or role) to a ProWiki group.
CREATE TABLE group_mappings (
    provider       text NOT NULL,
    external_group text NOT NULL,
    group_id       uuid NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    PRIMARY KEY (provider, external_group, group_id)
);

-- Short-lived state for an OIDC login in progress.
CREATE TABLE oidc_states (
    state       text        PRIMARY KEY,
    provider    text        NOT NULL,
    nonce       text        NOT NULL,
    verifier    text        NOT NULL,
    redirect_to text        NOT NULL,
    expires_at  timestamptz NOT NULL
);

-- Browser sessions. Only a SHA-256 hash of the cookie value is stored.
CREATE TABLE sessions (
    token_hash   bytea       PRIMARY KEY,
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    user_agent   text        NOT NULL DEFAULT '',
    ip           text        NOT NULL DEFAULT ''
);
CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

-- Personal API tokens for the REST API and MCP. Only a hash is stored.
CREATE TABLE api_tokens (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text        NOT NULL,
    token_hash   bytea       NOT NULL UNIQUE,
    prefix       text        NOT NULL,
    read_only    boolean     NOT NULL DEFAULT false,
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz,
    last_used_at timestamptz,
    revoked_at   timestamptz
);
CREATE INDEX api_tokens_user_idx ON api_tokens (user_id);

-- +goose Down
DROP TABLE api_tokens;
DROP TABLE sessions;
DROP TABLE oidc_states;
DROP TABLE group_mappings;
DROP TABLE group_members;
DROP TABLE groups;
DROP TABLE user_identities;
DROP TABLE users;
