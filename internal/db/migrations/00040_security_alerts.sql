-- +goose Up
-- Blocked client addresses. Requests from an address with an active block
-- are refused, except for signed-in superadmins. Blocks are set by hand in
-- the security view or automatically by security alerts, and expire.
CREATE TABLE ip_blocks (
    ip            text        PRIMARY KEY CHECK (ip <> ''),
    reason        text        NOT NULL DEFAULT '',
    automatic     boolean     NOT NULL DEFAULT false,
    blocked_by    uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    blocked_until timestamptz NOT NULL
);

-- Security alerts reach superadmins as notifications of their own kind.
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created', 'updated', 'reminder', 'security'));

-- +goose Down
DELETE FROM notifications WHERE kind = 'security';
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created', 'updated', 'reminder'));
DROP TABLE ip_blocks;
