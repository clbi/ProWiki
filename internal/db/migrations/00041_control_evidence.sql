-- +goose Up
-- Evidence reminders for controls: a control can say how often evidence
-- must be collected, files can be attached to a control as evidence, and
-- the owner is reminded before and when evidence is due.
ALTER TABLE controls
    ADD COLUMN evidence_frequency_months int CHECK (evidence_frequency_months BETWEEN 1 AND 60),
    ADD COLUMN last_evidence_at          date;

-- Evidence files attached to a control.
ALTER TABLE attachments ADD COLUMN control_id uuid REFERENCES controls (id) ON DELETE CASCADE;
ALTER TABLE attachments DROP CONSTRAINT attachments_check;
ALTER TABLE attachments ADD CONSTRAINT attachments_owner_check CHECK (num_nonnulls(page_id, item_id, control_id) = 1);
CREATE INDEX attachments_control ON attachments (control_id) WHERE control_id IS NOT NULL;

-- Reminders already sent, so each is sent once per due date. Collecting
-- evidence gives a new due date and new reminders.
CREATE TABLE control_evidence_reminders (
    control_id uuid        NOT NULL REFERENCES controls (id) ON DELETE CASCADE,
    kind       text        NOT NULL,
    due        date        NOT NULL,
    sent_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (control_id, kind, due)
);

-- +goose Down
DROP TABLE control_evidence_reminders;
DELETE FROM attachments WHERE control_id IS NOT NULL;
ALTER TABLE attachments DROP CONSTRAINT attachments_owner_check;
ALTER TABLE attachments ADD CONSTRAINT attachments_check CHECK ((page_id IS NULL) <> (item_id IS NULL));
ALTER TABLE attachments DROP COLUMN control_id;
ALTER TABLE controls DROP COLUMN evidence_frequency_months, DROP COLUMN last_evidence_at;
