-- +goose Up
-- Imports from Jira and Confluence (Atlassian Cloud). The credentials are
-- never stored: an import runs in the server process while it is open.
CREATE TABLE imports (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    source       text        NOT NULL CHECK (source IN ('jira', 'confluence')),
    site         text        NOT NULL,
    external_key text        NOT NULL,
    space_id     uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    status       text        NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'failed')),
    created      int         NOT NULL DEFAULT 0,
    skipped      int         NOT NULL DEFAULT 0,
    warnings     text[]      NOT NULL DEFAULT '{}',
    error        text        NOT NULL DEFAULT '',
    created_by   uuid        REFERENCES users (id) ON DELETE SET NULL,
    started_at   timestamptz NOT NULL DEFAULT now(),
    finished_at  timestamptz
);
CREATE INDEX imports_started_idx ON imports (started_at DESC);

-- What each imported issue, page or comment became, so a second run skips
-- it and links and parents can be resolved.
CREATE TABLE import_objects (
    source      text NOT NULL,
    site        text NOT NULL,
    space_id    uuid NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    external_id text NOT NULL,
    object_type text NOT NULL CHECK (object_type IN ('item', 'page', 'comment')),
    object_id   uuid NOT NULL,
    url         text NOT NULL DEFAULT '',
    PRIMARY KEY (source, site, space_id, object_type, external_id)
);

ALTER TABLE audit_log DROP CONSTRAINT audit_log_source_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_source_check CHECK (source IN ('ui', 'api', 'webhook', 'mcp', 'ai', 'system', 'scim', 'import'));

-- +goose Down
ALTER TABLE audit_log DROP CONSTRAINT audit_log_source_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_source_check CHECK (source IN ('ui', 'api', 'webhook', 'mcp', 'ai', 'system', 'scim')) NOT VALID;
DROP TABLE import_objects;
DROP TABLE imports;
