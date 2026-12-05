-- +goose Up
-- Support spaces: tickets that come in by email, replies sent from ProWiki,
-- and the conversation on each ticket.
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support'));

-- A mailbox a support space reads (IMAP or Microsoft Graph) and replies from
-- (SMTP or Graph). Passwords and client secrets are sealed with
-- PROWIKI_SECRET_KEY in secret_enc.
CREATE TABLE support_mailboxes (
    id             uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id       uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    kind           text        NOT NULL CHECK (kind IN ('imap', 'graph')),
    name           text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    address        text        NOT NULL,
    config         jsonb       NOT NULL DEFAULT '{}',
    secret_enc     bytea       NOT NULL,
    item_type      text        NOT NULL DEFAULT 'ticket',
    signature      text        NOT NULL DEFAULT '',
    enabled        boolean     NOT NULL DEFAULT true,
    state          jsonb       NOT NULL DEFAULT '{}',
    polling_until  timestamptz,
    last_polled_at timestamptz,
    last_error     text        NOT NULL DEFAULT '',
    created_by     uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX support_mailboxes_space_idx ON support_mailboxes (space_id);

-- Emails on a ticket, received and sent.
CREATE TABLE support_messages (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id     uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    mailbox_id  uuid        REFERENCES support_mailboxes (id) ON DELETE SET NULL,
    direction   text        NOT NULL CHECK (direction IN ('in', 'out')),
    from_addr   text        NOT NULL DEFAULT '',
    from_name   text        NOT NULL DEFAULT '',
    to_addrs    text[]      NOT NULL DEFAULT '{}',
    cc_addrs    text[]      NOT NULL DEFAULT '{}',
    subject     text        NOT NULL DEFAULT '',
    body        text        NOT NULL DEFAULT '',
    quoted      text        NOT NULL DEFAULT '',
    message_id  text        NOT NULL DEFAULT '',
    in_reply_to text        NOT NULL DEFAULT '',
    refs        text[]      NOT NULL DEFAULT '{}',
    external_id text        NOT NULL DEFAULT '',
    auto        boolean     NOT NULL DEFAULT false,
    author_id   uuid        REFERENCES users (id) ON DELETE SET NULL,
    status      text        NOT NULL DEFAULT 'received' CHECK (status IN ('received', 'queued', 'sent', 'failed')),
    error       text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    sent_at     timestamptz
);
CREATE INDEX support_messages_item_idx ON support_messages (item_id, created_at);
CREATE INDEX support_messages_message_id_idx ON support_messages (message_id) WHERE message_id <> '';
CREATE UNIQUE INDEX support_messages_inbound_uniq ON support_messages (mailbox_id, message_id)
    WHERE direction = 'in' AND message_id <> '';

-- +goose Down
DROP TABLE support_messages;
DROP TABLE support_mailboxes;
UPDATE spaces SET type = 'general' WHERE type = 'support';
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general'));
