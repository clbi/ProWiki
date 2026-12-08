-- +goose Up
-- Encrypted backups of the database and attachments, sent to a storage
-- backend on a schedule or on demand. Each run is kept here, also after
-- its files are deleted by retention.
CREATE TABLE backup_runs (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    name        text        NOT NULL UNIQUE,
    trigger     text        NOT NULL CHECK (trigger IN ('scheduled', 'manual')),
    state       text        NOT NULL CHECK (state IN ('running', 'succeeded', 'failed')),
    target      text        NOT NULL,
    started_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    started_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz,
    parts       int         NOT NULL DEFAULT 0,
    size        bigint      NOT NULL DEFAULT 0,
    tables      int         NOT NULL DEFAULT 0,
    rows        bigint      NOT NULL DEFAULT 0,
    files       int         NOT NULL DEFAULT 0,
    missing     int         NOT NULL DEFAULT 0,
    error       text,
    deleted_at  timestamptz
);

CREATE INDEX backup_runs_started_idx ON backup_runs (started_at DESC);

-- Failed backups reach superadmins as notifications of their own kind.
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created', 'updated', 'reminder', 'security', 'backup'));

-- +goose Down
DROP TABLE backup_runs;
DELETE FROM notifications WHERE kind = 'backup';
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created', 'updated', 'reminder', 'security'));
