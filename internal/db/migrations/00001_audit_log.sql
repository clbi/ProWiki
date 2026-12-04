-- +goose Up
-- Append-only audit trail for every change made through ProWiki (ADR 0008).
CREATE TABLE audit_log (
    id          uuid        NOT NULL DEFAULT gen_random_uuid(),
    occurred_at timestamptz NOT NULL DEFAULT now(),
    actor_id    uuid,
    actor_type  text        NOT NULL CHECK (actor_type IN ('user', 'system', 'api', 'webhook', 'mcp', 'ai')),
    source      text        NOT NULL CHECK (source IN ('ui', 'api', 'webhook', 'mcp', 'ai', 'system')),
    action      text        NOT NULL,
    object_type text        NOT NULL,
    object_id   text        NOT NULL,
    space_id    uuid,
    before      jsonb,
    after       jsonb,
    metadata    jsonb       NOT NULL DEFAULT '{}'::jsonb,
    PRIMARY KEY (id, occurred_at)
) PARTITION BY RANGE (occurred_at);

CREATE TABLE audit_log_default PARTITION OF audit_log DEFAULT;

CREATE INDEX audit_log_object_idx ON audit_log (object_type, object_id, occurred_at DESC);
CREATE INDEX audit_log_actor_idx ON audit_log (actor_id, occurred_at DESC);
CREATE INDEX audit_log_space_idx ON audit_log (space_id, occurred_at DESC);

-- +goose StatementBegin
CREATE FUNCTION audit_log_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only';
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER audit_log_append_only
    BEFORE UPDATE OR DELETE ON audit_log
    FOR EACH ROW EXECUTE FUNCTION audit_log_reject_change();

-- Creates monthly partitions from the current month up to months_ahead
-- months ahead. Safe to call repeatedly.
-- +goose StatementBegin
CREATE FUNCTION audit_log_ensure_partitions(months_ahead int) RETURNS void
LANGUAGE plpgsql
SET search_path FROM CURRENT
AS $$
DECLARE
    month_start timestamptz;
    part_name   text;
BEGIN
    -- Serialize concurrent callers (several replicas may start at once).
    PERFORM pg_advisory_xact_lock(hashtext('prowiki.audit_log_partitions'));
    FOR i IN 0..months_ahead LOOP
        month_start := (date_trunc('month', now() AT TIME ZONE 'UTC') + make_interval(months => i)) AT TIME ZONE 'UTC';
        part_name := 'audit_log_' || to_char(month_start AT TIME ZONE 'UTC', 'YYYYMM');
        IF to_regclass(part_name) IS NULL THEN
            EXECUTE format(
                'CREATE TABLE %I PARTITION OF audit_log FOR VALUES FROM (%L) TO (%L)',
                part_name, month_start, month_start + interval '1 month');
        END IF;
    END LOOP;
END;
$$;
-- +goose StatementEnd

SELECT audit_log_ensure_partitions(2);

-- +goose Down
DROP TABLE audit_log;
DROP FUNCTION audit_log_ensure_partitions(int);
DROP FUNCTION audit_log_reject_change();
