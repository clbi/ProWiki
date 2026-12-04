-- +goose Up
-- In-app AI assistant (backlog G-15, G-16).

-- Spaces can opt out of AI: neither the assistant nor MCP clients see them.
ALTER TABLE spaces ADD COLUMN ai_enabled boolean NOT NULL DEFAULT true;

-- One row per assistant request, for admins to review usage.
CREATE TABLE ai_runs (
    id            uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       uuid        REFERENCES users (id) ON DELETE SET NULL,
    provider      text        NOT NULL,
    model         text        NOT NULL,
    status        text        NOT NULL CHECK (status IN ('running', 'completed', 'awaiting_confirmation', 'failed')),
    prompt        text        NOT NULL DEFAULT '',
    tool_calls    jsonb       NOT NULL DEFAULT '[]',
    input_tokens  integer     NOT NULL DEFAULT 0,
    output_tokens integer     NOT NULL DEFAULT 0,
    error         text        NOT NULL DEFAULT '',
    started_at    timestamptz NOT NULL DEFAULT now(),
    finished_at   timestamptz
);
CREATE INDEX ai_runs_started_idx ON ai_runs (started_at DESC);
CREATE INDEX ai_runs_user_idx ON ai_runs (user_id, started_at DESC);

-- +goose Down
DROP TABLE ai_runs;
ALTER TABLE spaces DROP COLUMN ai_enabled;
