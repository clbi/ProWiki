-- +goose Up

-- Full-text search (P-14). Pages already have pages_search_idx; the
-- expressions here must match the ones in internal/search.
CREATE INDEX items_search_idx ON items USING gin (to_tsvector('simple', title || ' ' || description_text)) WHERE deleted_at IS NULL;
CREATE INDEX comments_search_idx ON comments USING gin (to_tsvector('simple', body_text)) WHERE deleted_at IS NULL;

-- +goose Down
DROP INDEX comments_search_idx;
DROP INDEX items_search_idx;
