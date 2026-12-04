-- +goose Up
-- Page properties and templates (backlog P-07).

-- Properties: document control metadata usable in queries and, later, the
-- annual wheel (review this policy every 12 months).
ALTER TABLE pages
    ADD COLUMN owner_id               uuid REFERENCES users (id) ON DELETE SET NULL,
    ADD COLUMN status                 text NOT NULL DEFAULT ''
        CHECK (status IN ('', 'draft', 'in_review', 'approved', 'retired')),
    ADD COLUMN classification         text NOT NULL DEFAULT ''
        CHECK (classification IN ('', 'public', 'internal', 'confidential', 'restricted')),
    ADD COLUMN review_date            date,
    ADD COLUMN review_interval_months integer CHECK (review_interval_months BETWEEN 1 AND 120),
    ADD COLUMN last_reviewed_at       timestamptz,
    ADD COLUMN last_reviewed_by       uuid REFERENCES users (id) ON DELETE SET NULL,
    ADD COLUMN properties             jsonb NOT NULL DEFAULT '{}'::jsonb;
CREATE INDEX pages_review_idx ON pages (review_date) WHERE deleted_at IS NULL AND review_date IS NOT NULL;

-- Templates: global (space_id NULL) or per space. Built-in templates ship
-- with ProWiki and can be edited by global admins.
CREATE TABLE page_templates (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    uuid        REFERENCES spaces (id) ON DELETE CASCADE,
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    description text        NOT NULL DEFAULT '',
    title       text        NOT NULL DEFAULT '',
    body        jsonb       NOT NULL DEFAULT '{"type":"doc","content":[]}'::jsonb,
    properties  jsonb       NOT NULL DEFAULT '{}'::jsonb,
    created_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX page_templates_name_idx
    ON page_templates (coalesce(space_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name));

-- +goose Down
DROP TABLE page_templates;
DROP INDEX pages_review_idx;
ALTER TABLE pages DROP COLUMN properties, DROP COLUMN last_reviewed_by, DROP COLUMN last_reviewed_at,
    DROP COLUMN review_interval_months, DROP COLUMN review_date, DROP COLUMN classification,
    DROP COLUMN status, DROP COLUMN owner_id;
