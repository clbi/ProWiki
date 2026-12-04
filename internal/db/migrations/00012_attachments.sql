-- +goose Up
-- Attachments (backlog P-06): files on pages and items. Content lives in
-- the data column by default (ADR 0002) or in S3-compatible storage under
-- the attachment id when configured.
CREATE TABLE attachments (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id     uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    page_id      uuid        REFERENCES pages (id) ON DELETE CASCADE,
    item_id      uuid        REFERENCES items (id) ON DELETE CASCADE,
    filename     text        NOT NULL CHECK (length(filename) BETWEEN 1 AND 255),
    content_type text        NOT NULL,
    size         bigint      NOT NULL CHECK (size >= 0),
    sha256       text        NOT NULL,
    storage      text        NOT NULL CHECK (storage IN ('db', 's3')),
    data         bytea,
    uploaded_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    CHECK ((page_id IS NULL) <> (item_id IS NULL)),
    CHECK ((storage = 'db') = (data IS NOT NULL))
);
CREATE INDEX attachments_page_idx ON attachments (page_id, created_at) WHERE page_id IS NOT NULL;
CREATE INDEX attachments_item_idx ON attachments (item_id, created_at) WHERE item_id IS NOT NULL;

-- +goose Down
DROP TABLE attachments;
