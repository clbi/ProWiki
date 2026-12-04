-- +goose Up
-- Saved item views (backlog P-12 follow-up): a named query for the item list
-- or a board's filter settings. Private to the owner unless shared with the
-- space.
CREATE TABLE saved_views (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id   uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    owner_id   uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('list', 'board')),
    name       text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    query      text        NOT NULL DEFAULT '',
    config     jsonb       NOT NULL DEFAULT '{}',
    shared     boolean     NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX saved_views_space_idx ON saved_views (space_id, kind);

-- +goose Down
DROP TABLE saved_views;
