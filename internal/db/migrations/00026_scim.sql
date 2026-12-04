-- +goose Up
-- SCIM 2.0 provisioning (RFC 7643/7644), for example from Microsoft Entra ID.
-- The identity provider creates, updates and disables users and manages
-- the members of the groups it provisions.
ALTER TABLE users ADD COLUMN scim_external_id text;
CREATE UNIQUE INDEX users_scim_external_idx ON users (scim_external_id) WHERE scim_external_id IS NOT NULL;

ALTER TABLE groups ADD COLUMN scim_external_id text;
CREATE UNIQUE INDEX groups_scim_external_idx ON groups (scim_external_id) WHERE scim_external_id IS NOT NULL;

-- Memberships from SCIM are kept apart from local and sign-in (idp) ones.
ALTER TABLE group_members DROP CONSTRAINT group_members_source_check;
ALTER TABLE group_members ADD CONSTRAINT group_members_source_check CHECK (source IN ('local', 'idp', 'scim'));

ALTER TABLE audit_log DROP CONSTRAINT audit_log_actor_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_actor_type_check CHECK (actor_type IN ('user', 'system', 'api', 'webhook', 'mcp', 'ai', 'scim'));
ALTER TABLE audit_log DROP CONSTRAINT audit_log_source_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_source_check CHECK (source IN ('ui', 'api', 'webhook', 'mcp', 'ai', 'system', 'scim'));

-- Bearer tokens for the SCIM endpoint. Only a hash is stored.
CREATE TABLE scim_tokens (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text        NOT NULL,
    token_hash   bytea       NOT NULL UNIQUE,
    prefix       text        NOT NULL,
    created_by   uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_used_at timestamptz,
    revoked_at   timestamptz
);

-- +goose Down
DROP TABLE scim_tokens;
-- The audit log is append-only, so old SCIM rows stay; the checks skip them.
ALTER TABLE audit_log DROP CONSTRAINT audit_log_source_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_source_check CHECK (source IN ('ui', 'api', 'webhook', 'mcp', 'ai', 'system')) NOT VALID;
ALTER TABLE audit_log DROP CONSTRAINT audit_log_actor_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_actor_type_check CHECK (actor_type IN ('user', 'system', 'api', 'webhook', 'mcp', 'ai')) NOT VALID;
DELETE FROM group_members WHERE source = 'scim';
ALTER TABLE group_members DROP CONSTRAINT group_members_source_check;
ALTER TABLE group_members ADD CONSTRAINT group_members_source_check CHECK (source IN ('local', 'idp'));
DROP INDEX groups_scim_external_idx;
ALTER TABLE groups DROP COLUMN scim_external_id;
DROP INDEX users_scim_external_idx;
ALTER TABLE users DROP COLUMN scim_external_id;
