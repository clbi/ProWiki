-- +goose Up
-- GDPR right to erasure (Art. 17) in the CRM. Erasing a contact deletes the
-- person and what is only about them, unlinks them from deals and shared
-- activities, blanks their name, email and phone in the space's free text
-- and redacts them from the CRM's audit history. Deal values, stages and
-- outcomes stay, so pipeline figures still add up.
--
-- crm_erasures is the record that an erasure happened: who, when, under
-- which case reference and how much was removed. It holds no personal data
-- of the person erased.
CREATE TABLE crm_erasures (
    id                     uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id               uuid        REFERENCES spaces (id) ON DELETE SET NULL,
    case_reference         text        NOT NULL CHECK (case_reference <> ''),
    request_item_id        uuid        REFERENCES items (id) ON DELETE SET NULL,
    erased_by              uuid        REFERENCES users (id) ON DELETE SET NULL,
    erased_at              timestamptz NOT NULL DEFAULT now(),
    activities_deleted     integer     NOT NULL DEFAULT 0,
    links_removed          integer     NOT NULL DEFAULT 0,
    texts_scrubbed         integer     NOT NULL DEFAULT 0,
    audit_entries_redacted integer     NOT NULL DEFAULT 0
);
CREATE INDEX crm_erasures_space_idx ON crm_erasures (space_id, erased_at DESC);

-- The audit log stays append-only, with one exception: a transaction that
-- sets prowiki.audit_redact to 'on' may rewrite an entry's values (before,
-- after, metadata) to redact erased personal data. Who did what, when and
-- to which object can never change, and entries can never be deleted.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'UPDATE' AND current_setting('prowiki.audit_redact', true) = 'on'
        AND NEW.id = OLD.id AND NEW.occurred_at = OLD.occurred_at
        AND NEW.actor_id IS NOT DISTINCT FROM OLD.actor_id AND NEW.actor_type = OLD.actor_type
        AND NEW.source = OLD.source AND NEW.action = OLD.action
        AND NEW.object_type = OLD.object_type AND NEW.object_id = OLD.object_id
        AND NEW.space_id IS NOT DISTINCT FROM OLD.space_id THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'audit_log is append-only';
END;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_reject_change() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'audit_log is append-only';
END;
$$;
-- +goose StatementEnd
DROP TABLE crm_erasures;
