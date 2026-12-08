-- +goose Up
-- Periodic background work (recurring items, reminders, polling, backups,
-- housekeeping). One row per task: replicas claim a run here, so each task
-- runs once per interval across all replicas, and superadmins can see when
-- it last ran and whether it failed.
CREATE TABLE scheduled_tasks (
    name        text        PRIMARY KEY,
    started_at  timestamptz,
    finished_at timestamptz,
    lease_until timestamptz,
    last_error  text        NOT NULL DEFAULT '',
    runs        bigint      NOT NULL DEFAULT 0,
    failures    bigint      NOT NULL DEFAULT 0
);

-- +goose Down
DROP TABLE scheduled_tasks;
