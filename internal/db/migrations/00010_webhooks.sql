-- +goose Up
-- Generic webhooks (spec 7.2, backlog P-19): inbound endpoints that map a
-- JSON payload to an item and fire automation rules, and outbound
-- subscriptions that receive signed events with retries.

ALTER TABLE integrations DROP CONSTRAINT integrations_kind_check;
ALTER TABLE integrations ADD CONSTRAINT integrations_kind_check CHECK (kind IN ('gitlab', 'webhook'));

-- Rules for webhook.received can be limited to one endpoint and one event.
ALTER TABLE automation_rules
    ADD COLUMN integration_id uuid REFERENCES integrations (id) ON DELETE CASCADE,
    ADD COLUMN event text NOT NULL DEFAULT '';

CREATE TABLE webhook_subscriptions (
    id         uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id   uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    name       text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    url        text        NOT NULL,
    events     text[]      NOT NULL,
    -- Kept readable: every payload is signed with it (HMAC-SHA256).
    secret     text        NOT NULL,
    enabled    boolean     NOT NULL DEFAULT true,
    created_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX webhook_subscriptions_space_idx ON webhook_subscriptions (space_id) WHERE enabled;

CREATE TABLE webhook_sends (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id uuid        NOT NULL REFERENCES webhook_subscriptions (id) ON DELETE CASCADE,
    event           text        NOT NULL,
    payload         jsonb       NOT NULL,
    status          text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'retrying', 'sent', 'failed')),
    attempts        int         NOT NULL DEFAULT 0,
    response_code   int,
    last_error      text        NOT NULL DEFAULT '',
    created_at      timestamptz NOT NULL DEFAULT now(),
    sent_at         timestamptz
);
CREATE INDEX webhook_sends_subscription_idx ON webhook_sends (subscription_id, created_at DESC);

-- +goose Down
DROP TABLE webhook_sends;
DROP TABLE webhook_subscriptions;
ALTER TABLE automation_rules DROP COLUMN event, DROP COLUMN integration_id;
DELETE FROM integrations WHERE kind = 'webhook';
ALTER TABLE integrations DROP CONSTRAINT integrations_kind_check;
ALTER TABLE integrations ADD CONSTRAINT integrations_kind_check CHECK (kind IN ('gitlab'));
