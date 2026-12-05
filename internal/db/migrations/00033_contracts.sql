-- +goose Up
-- Contract spaces: contracts with parties, value, term and notice period,
-- reminders before the notice deadline, and links to vendors.
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts'));

-- A contract item "is contract for" a vendor (or any other item).
ALTER TABLE item_links DROP CONSTRAINT item_links_type_check;
ALTER TABLE item_links ADD CONSTRAINT item_links_type_check
    CHECK (type IN ('blocks', 'relates_to', 'duplicates', 'mitigates', 'implements', 'evidence_for', 'contract_for'));

ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created', 'updated', 'reminder'));

-- Reminders already sent, so each is sent once per deadline. A new end
-- date or notice period gives a new deadline and new reminders.
CREATE TABLE contract_reminders (
    item_id  uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    kind     text        NOT NULL,
    deadline date        NOT NULL,
    sent_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (item_id, kind, deadline)
);

-- +goose Down
DROP TABLE contract_reminders;
DELETE FROM notifications WHERE kind = 'reminder';
ALTER TABLE notifications DROP CONSTRAINT notifications_kind_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_kind_check
    CHECK (kind IN ('assigned', 'comment', 'status', 'mention', 'created', 'updated'));
DELETE FROM item_links WHERE type = 'contract_for';
ALTER TABLE item_links DROP CONSTRAINT item_links_type_check;
ALTER TABLE item_links ADD CONSTRAINT item_links_type_check
    CHECK (type IN ('blocks', 'relates_to', 'duplicates', 'mitigates', 'implements', 'evidence_for'));
UPDATE spaces SET type = 'general' WHERE type = 'contracts';
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support'));
