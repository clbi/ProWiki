-- +goose Up

-- Notifications (P-15): watchers of items and pages, an in-app inbox, and
-- per-user email settings.
CREATE TABLE watchers (
    item_id    uuid        REFERENCES items (id) ON DELETE CASCADE,
    page_id    uuid        REFERENCES pages (id) ON DELETE CASCADE,
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (num_nonnulls(item_id, page_id) = 1),
    UNIQUE NULLS NOT DISTINCT (item_id, page_id, user_id)
);
CREATE INDEX watchers_user_idx ON watchers (user_id);

CREATE TABLE notifications (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id    uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created')),
    item_id    uuid        REFERENCES items (id) ON DELETE CASCADE,
    page_id    uuid        REFERENCES pages (id) ON DELETE CASCADE,
    actor_id   uuid        REFERENCES users (id) ON DELETE SET NULL,
    -- What it is about (e.g. "SHOP-12 Pay with Swish") and what happened.
    title      text        NOT NULL,
    body       text        NOT NULL DEFAULT '',
    -- Path in the web app, e.g. /spaces/SHOP/items/SHOP-12.
    link       text        NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    read_at    timestamptz,
    emailed_at timestamptz
);
CREATE INDEX notifications_user_idx ON notifications (user_id, created_at DESC);
CREATE INDEX notifications_unread_idx ON notifications (user_id) WHERE read_at IS NULL;

CREATE TABLE notification_settings (
    user_id    uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    -- off: inbox only; instant: one email per notification; daily: a digest.
    email      text        NOT NULL DEFAULT 'instant' CHECK (email IN ('off', 'instant', 'daily')),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE notification_settings;
DROP TABLE notifications;
DROP TABLE watchers;
