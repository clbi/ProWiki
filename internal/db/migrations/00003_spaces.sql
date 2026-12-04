-- +goose Up
-- Spaces and space roles (spec 4.2, ADR 0004).

CREATE TABLE spaces (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    key         text        NOT NULL UNIQUE CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$'),
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    description text        NOT NULL DEFAULT '',
    type        text        NOT NULL CHECK (type IN ('product', 'management-system', 'team', 'general')),
    created_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);

-- A grant of a space role to a user or a group.
CREATE TABLE space_members (
    space_id       uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    principal_type text        NOT NULL CHECK (principal_type IN ('user', 'group')),
    principal_id   uuid        NOT NULL,
    role           text        NOT NULL CHECK (role IN ('viewer', 'editor', 'admin')),
    created_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, principal_type, principal_id)
);
CREATE INDEX space_members_principal_idx ON space_members (principal_type, principal_id);

-- Remove grants when the user or group is deleted (no polymorphic FK).
-- +goose StatementBegin
CREATE FUNCTION space_members_cleanup() RETURNS trigger
LANGUAGE plpgsql
SET search_path FROM CURRENT
AS $$
BEGIN
    DELETE FROM space_members WHERE principal_type = TG_ARGV[0] AND principal_id = OLD.id;
    RETURN OLD;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER users_space_members_cleanup AFTER DELETE ON users
    FOR EACH ROW EXECUTE FUNCTION space_members_cleanup('user');
CREATE TRIGGER groups_space_members_cleanup AFTER DELETE ON groups
    FOR EACH ROW EXECUTE FUNCTION space_members_cleanup('group');

-- +goose Down
DROP TRIGGER groups_space_members_cleanup ON groups;
DROP TRIGGER users_space_members_cleanup ON users;
DROP FUNCTION space_members_cleanup();
DROP TABLE space_members;
DROP TABLE spaces;
