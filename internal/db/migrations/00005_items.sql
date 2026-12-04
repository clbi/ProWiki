-- +goose Up
-- Workflows, item types, custom fields, items, links, comments and history
-- (spec 4.4, 4.5, 12).

-- Per-space counter for item keys such as ISMS-123.
ALTER TABLE spaces ADD COLUMN item_seq bigint NOT NULL DEFAULT 0;

CREATE TABLE workflows (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id   uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    name       text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX workflows_name_idx ON workflows (space_id, lower(name));

CREATE TABLE statuses (
    id          uuid    PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id uuid    NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    name        text    NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    category    text    NOT NULL CHECK (category IN ('todo', 'in_progress', 'done')),
    position    int     NOT NULL DEFAULT 0,
    wip_limit   int     CHECK (wip_limit > 0)
);
CREATE UNIQUE INDEX statuses_name_idx ON statuses (workflow_id, lower(name));

-- An allowed move between statuses. from_status_id NULL means "from any status".
CREATE TABLE transitions (
    id              uuid   PRIMARY KEY DEFAULT gen_random_uuid(),
    workflow_id     uuid   NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
    from_status_id  uuid   REFERENCES statuses (id) ON DELETE CASCADE,
    to_status_id    uuid   NOT NULL REFERENCES statuses (id) ON DELETE CASCADE,
    name            text   NOT NULL DEFAULT '',
    required_role   text   CHECK (required_role IN ('editor', 'admin')),
    required_fields text[] NOT NULL DEFAULT '{}',
    UNIQUE NULLS NOT DISTINCT (workflow_id, from_status_id, to_status_id)
);

CREATE TABLE item_types (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    key         text        NOT NULL CHECK (key ~ '^[a-z][a-z0-9-]{0,29}$'),
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    description text        NOT NULL DEFAULT '',
    color       text        NOT NULL DEFAULT 'slate',
    workflow_id uuid        NOT NULL REFERENCES workflows (id),
    -- Hierarchy: an item's parent must have a higher level (initiative 3 > epic 2 > story 1 > task 0).
    level       int         NOT NULL DEFAULT 0 CHECK (level BETWEEN 0 AND 9),
    position    int         NOT NULL DEFAULT 0,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (space_id, key)
);

CREATE TABLE field_definitions (
    id           uuid    PRIMARY KEY DEFAULT gen_random_uuid(),
    item_type_id uuid    NOT NULL REFERENCES item_types (id) ON DELETE CASCADE,
    key          text    NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,39}$'),
    name         text    NOT NULL CHECK (length(name) BETWEEN 1 AND 60),
    type         text    NOT NULL CHECK (type IN ('text', 'number', 'select', 'multi_select', 'user', 'date', 'url', 'rating')),
    options      text[]  NOT NULL DEFAULT '{}',
    required     boolean NOT NULL DEFAULT false,
    position     int     NOT NULL DEFAULT 0,
    UNIQUE (item_type_id, key)
);

CREATE TABLE items (
    id               uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id         uuid          NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    number           bigint        NOT NULL,
    type_id          uuid          NOT NULL REFERENCES item_types (id),
    status_id        uuid          NOT NULL REFERENCES statuses (id),
    parent_id        uuid          REFERENCES items (id) ON DELETE SET NULL,
    title            text          NOT NULL CHECK (length(title) BETWEEN 1 AND 500),
    description      jsonb,
    description_text text          NOT NULL DEFAULT '',
    assignee_id      uuid          REFERENCES users (id) ON DELETE SET NULL,
    reporter_id      uuid          REFERENCES users (id) ON DELETE SET NULL,
    priority         text          NOT NULL DEFAULT 'medium' CHECK (priority IN ('lowest', 'low', 'medium', 'high', 'highest')),
    labels           text[]        NOT NULL DEFAULT '{}',
    start_date       date,
    due_date         date,
    estimate         numeric(10, 2),
    fields           jsonb         NOT NULL DEFAULT '{}',
    -- Order within a board column; lower comes first.
    rank             double precision NOT NULL DEFAULT 0,
    version          int           NOT NULL DEFAULT 1,
    created_at       timestamptz   NOT NULL DEFAULT now(),
    updated_at       timestamptz   NOT NULL DEFAULT now(),
    resolved_at      timestamptz,
    deleted_at       timestamptz,
    UNIQUE (space_id, number)
);
CREATE INDEX items_space_status_idx ON items (space_id, status_id, rank) WHERE deleted_at IS NULL;
CREATE INDEX items_assignee_idx ON items (assignee_id) WHERE deleted_at IS NULL;
CREATE INDEX items_parent_idx ON items (parent_id);
CREATE INDEX items_labels_idx ON items USING gin (labels);

-- One row per change: changes is a list of {field, from, to}.
CREATE TABLE item_history (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    item_id    uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    actor_id   uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    changes    jsonb       NOT NULL
);
CREATE INDEX item_history_item_idx ON item_history (item_id, id);

CREATE TABLE item_links (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    source_id  uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    target_id  uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    type       text        NOT NULL CHECK (type IN ('blocks', 'relates_to', 'duplicates', 'mitigates', 'implements', 'evidence_for')),
    created_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (source_id <> target_id),
    UNIQUE (source_id, target_id, type)
);
CREATE INDEX item_links_target_idx ON item_links (target_id);

-- Comments on items now and on pages later (P-05).
CREATE TABLE comments (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id    uuid        REFERENCES items (id) ON DELETE CASCADE,
    page_id    uuid        REFERENCES pages (id) ON DELETE CASCADE,
    author_id  uuid        REFERENCES users (id) ON DELETE SET NULL,
    body       jsonb       NOT NULL,
    body_text  text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    CHECK (num_nonnulls(item_id, page_id) = 1)
);
CREATE INDEX comments_item_idx ON comments (item_id, created_at) WHERE item_id IS NOT NULL;
CREATE INDEX comments_page_idx ON comments (page_id, created_at) WHERE page_id IS NOT NULL;

-- +goose Down
DROP TABLE comments;
DROP TABLE item_links;
DROP TABLE item_history;
DROP TABLE items;
DROP TABLE field_definitions;
DROP TABLE item_types;
DROP TABLE transitions;
DROP TABLE statuses;
DROP TABLE workflows;
ALTER TABLE spaces DROP COLUMN item_seq;
