-- +goose Up
-- Global settings of the installation, one JSON value per key. The first
-- key is "ai" (backlog G-14..G-16): MCP server and assistant switches.
CREATE TABLE app_settings (
    key        text        PRIMARY KEY,
    value      jsonb       NOT NULL,
    updated_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE app_settings;
