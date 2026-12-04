-- +goose Up
-- Pages, versions and page restrictions (spec 4.3, ADR 0004).

CREATE TABLE pages (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id        uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    parent_id       uuid        REFERENCES pages (id) ON DELETE CASCADE,
    position        integer     NOT NULL DEFAULT 0,
    title           text        NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    -- Rich text document (TipTap/ProseMirror JSON) of the current version.
    body            jsonb       NOT NULL DEFAULT '{"type":"doc","content":[]}'::jsonb,
    -- Plain text of body, for search and diffs.
    body_text       text        NOT NULL DEFAULT '',
    current_version integer     NOT NULL DEFAULT 1,
    created_by      uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_by      uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    deleted_at      timestamptz,
    CHECK (parent_id IS DISTINCT FROM id)
);
CREATE INDEX pages_space_parent_idx ON pages (space_id, parent_id, position) WHERE deleted_at IS NULL;
CREATE INDEX pages_search_idx ON pages USING gin (to_tsvector('simple', title || ' ' || body_text)) WHERE deleted_at IS NULL;

-- Every save is an immutable version.
CREATE TABLE page_versions (
    page_id    uuid        NOT NULL REFERENCES pages (id) ON DELETE CASCADE,
    version    integer     NOT NULL,
    title      text        NOT NULL,
    body       jsonb       NOT NULL,
    body_text  text        NOT NULL,
    author_id  uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (page_id, version)
);

-- A page with restrictions of a kind is limited to the listed users and
-- groups. Restrictions are inherited by descendants and only narrow access.
CREATE TABLE page_restrictions (
    page_id        uuid NOT NULL REFERENCES pages (id) ON DELETE CASCADE,
    kind           text NOT NULL CHECK (kind IN ('view', 'edit')),
    principal_type text NOT NULL CHECK (principal_type IN ('user', 'group')),
    principal_id   uuid NOT NULL,
    PRIMARY KEY (page_id, kind, principal_type, principal_id)
);

-- Rows for deleted users or groups are kept on purpose: removing them could
-- empty a restriction list and open the page to everyone in the space.

-- +goose Down
DROP TABLE page_restrictions;
DROP TABLE page_versions;
DROP TABLE pages;
