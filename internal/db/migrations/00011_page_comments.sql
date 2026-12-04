-- +goose Up
-- Page comments (backlog P-05): threads with replies, inline comments that
-- quote the text they are about, and resolving. The comments table already
-- holds page comments (page_id); this adds what threads need.
ALTER TABLE comments
    ADD COLUMN parent_id   uuid REFERENCES comments (id) ON DELETE CASCADE,
    ADD COLUMN quote       text NOT NULL DEFAULT '',
    ADD COLUMN resolved_at timestamptz,
    ADD COLUMN resolved_by uuid REFERENCES users (id) ON DELETE SET NULL;
CREATE INDEX comments_parent_idx ON comments (parent_id) WHERE parent_id IS NOT NULL;

-- Watchers of a page hear when it changes.
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created', 'updated'));

-- +goose Down
DELETE FROM notifications WHERE kind = 'updated';
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created'));
DROP INDEX comments_parent_idx;
ALTER TABLE comments DROP COLUMN resolved_by, DROP COLUMN resolved_at, DROP COLUMN quote, DROP COLUMN parent_id;
