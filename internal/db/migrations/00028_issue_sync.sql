-- +goose Up
-- Issue sync: items of a space are copied to GitLab, GitHub or Azure DevOps
-- issues, kept up to date, and moved when the issue is closed or reopened.
-- Access tokens are encrypted with PROWIKI_SECRET_KEY.
CREATE TABLE tracker_connections (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id       uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    provider       text        NOT NULL CHECK (provider IN ('gitlab', 'github', 'azure-devops')),
    name           text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    base_url       text        NOT NULL,
    project        text        NOT NULL,
    work_item_type text        NOT NULL DEFAULT '',
    token_enc      bytea       NOT NULL,
    auto_types     text[]      NOT NULL DEFAULT '{}',
    enabled        boolean     NOT NULL DEFAULT true,
    last_polled_at timestamptz,
    last_error     text        NOT NULL DEFAULT '',
    created_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tracker_connections_space_idx ON tracker_connections (space_id);

-- An item is synced to at most one issue.
CREATE TABLE tracker_links (
    item_id       uuid        PRIMARY KEY REFERENCES items (id) ON DELETE CASCADE,
    connection_id uuid        NOT NULL REFERENCES tracker_connections (id) ON DELETE CASCADE,
    external_id   text        NOT NULL,
    external_key  text        NOT NULL,
    url           text        NOT NULL DEFAULT '',
    state         text        NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'closed')),
    synced_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (connection_id, external_id)
);

-- +goose Down
DROP TABLE tracker_links;
DROP TABLE tracker_connections;
