-- +goose Up
-- Labels on pages: free-form lowercase tags, like the labels on items.
ALTER TABLE pages ADD COLUMN labels text[] NOT NULL DEFAULT '{}';
CREATE INDEX pages_labels_idx ON pages USING gin (labels) WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX pages_labels_idx;
ALTER TABLE pages DROP COLUMN labels;
