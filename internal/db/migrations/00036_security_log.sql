-- +goose Up
-- Security log: suspicious requests (attack patterns, odd uploads, failed
-- sign-ins) and security-relevant admin changes, browsed by superadmins.
-- Unlike audit_log it also records anonymous events and where a request came
-- from. Secrets are never stored here.
CREATE TABLE security_events (
    id          bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    occurred_at timestamptz NOT NULL DEFAULT now(),
    category    text        NOT NULL CHECK (category IN ('attack', 'auth', 'upload', 'access', 'admin')),
    event       text        NOT NULL CHECK (event <> ''),
    severity    text        NOT NULL CHECK (severity IN ('info', 'low', 'medium', 'high')),
    message     text        NOT NULL DEFAULT '',
    actor_id    uuid        REFERENCES users (id) ON DELETE SET NULL,
    actor_type  text        NOT NULL DEFAULT '',
    ip          text        NOT NULL DEFAULT '',
    user_agent  text        NOT NULL DEFAULT '',
    method      text        NOT NULL DEFAULT '',
    path        text        NOT NULL DEFAULT '',
    request_id  text        NOT NULL DEFAULT '',
    details     jsonb       NOT NULL DEFAULT '{}'
);

CREATE INDEX security_events_time ON security_events (occurred_at DESC, id DESC);
CREATE INDEX security_events_category ON security_events (category, occurred_at DESC);
CREATE INDEX security_events_ip ON security_events (ip, occurred_at DESC);

-- +goose Down
DROP TABLE security_events;
