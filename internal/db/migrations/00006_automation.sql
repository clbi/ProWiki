-- +goose Up
-- Background jobs, automation rules, integrations (GitLab) and their
-- webhook deliveries, and links from items to external objects
-- (spec 4.5, 7.1; ADR 0002, 0006).

CREATE TABLE jobs (
    id           bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    kind         text        NOT NULL,
    payload      jsonb       NOT NULL DEFAULT '{}',
    run_at       timestamptz NOT NULL DEFAULT now(),
    attempts     int         NOT NULL DEFAULT 0,
    max_attempts int         NOT NULL DEFAULT 5,
    locked_until timestamptz,
    last_error   text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    done_at      timestamptz,
    failed_at    timestamptz
);
CREATE INDEX jobs_ready_idx ON jobs (run_at, id) WHERE done_at IS NULL AND failed_at IS NULL;

CREATE TABLE automation_rules (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id   uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    name       text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    enabled    boolean     NOT NULL DEFAULT true,
    trigger    text        NOT NULL,
    -- Optional query (query language) the item must match, plus trigger filters.
    condition  text        NOT NULL DEFAULT '',
    to_status  text        NOT NULL DEFAULT '',
    actions    jsonb       NOT NULL DEFAULT '[]',
    position   int         NOT NULL DEFAULT 0,
    created_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX automation_rules_trigger_idx ON automation_rules (space_id, trigger) WHERE enabled;

-- What each rule did, for debugging rules.
CREATE TABLE automation_runs (
    id         bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    rule_id    uuid        NOT NULL REFERENCES automation_rules (id) ON DELETE CASCADE,
    item_id    uuid        REFERENCES items (id) ON DELETE SET NULL,
    trigger    text        NOT NULL,
    outcome    text        NOT NULL CHECK (outcome IN ('done', 'skipped', 'failed')),
    message    text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX automation_runs_rule_idx ON automation_runs (rule_id, id DESC);

CREATE TABLE integrations (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    kind        text        NOT NULL CHECK (kind IN ('gitlab')),
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    -- SHA-256 of the webhook secret; the secret is shown once.
    secret_hash bytea       NOT NULL,
    config      jsonb       NOT NULL DEFAULT '{}',
    enabled     boolean     NOT NULL DEFAULT true,
    created_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX integrations_space_idx ON integrations (space_id);

CREATE TABLE webhook_deliveries (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    integration_id uuid        NOT NULL REFERENCES integrations (id) ON DELETE CASCADE,
    event_uuid     text,
    event          text        NOT NULL DEFAULT '',
    payload        jsonb       NOT NULL,
    status         text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'processed', 'ignored', 'failed')),
    result         text        NOT NULL DEFAULT '',
    received_at    timestamptz NOT NULL DEFAULT now(),
    processed_at   timestamptz,
    UNIQUE (integration_id, event_uuid)
);
CREATE INDEX webhook_deliveries_integration_idx ON webhook_deliveries (integration_id, received_at DESC);

CREATE TABLE external_links (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id        uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    integration_id uuid        REFERENCES integrations (id) ON DELETE SET NULL,
    kind           text        NOT NULL CHECK (kind IN ('gitlab_branch', 'gitlab_mr', 'gitlab_commit', 'gitlab_pipeline')),
    external_id    text        NOT NULL,
    url            text        NOT NULL DEFAULT '',
    title          text        NOT NULL DEFAULT '',
    state          text        NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (item_id, kind, external_id)
);
CREATE INDEX external_links_lookup_idx ON external_links (integration_id, kind, external_id);

-- +goose Down
DROP TABLE external_links;
DROP TABLE webhook_deliveries;
DROP TABLE integrations;
DROP TABLE automation_runs;
DROP TABLE automation_rules;
DROP TABLE jobs;
