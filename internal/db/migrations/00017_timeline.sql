-- +goose Up
-- Timeline (backlog G-10, spec 4.6): item types marked as milestones show
-- as diamonds at their due date instead of bars.
ALTER TABLE item_types ADD COLUMN is_milestone boolean NOT NULL DEFAULT false;
CREATE INDEX item_links_blocks_idx ON item_links (source_id) WHERE type = 'blocks';

-- +goose Down
DROP INDEX item_links_blocks_idx;
ALTER TABLE item_types DROP COLUMN is_milestone;
