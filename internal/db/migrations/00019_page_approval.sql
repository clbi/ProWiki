-- +goose Up
-- Page approval (backlog G-12, spec 4.3): document control for management
-- systems. On a page that requires approval, saving creates a draft that an
-- approver must approve before it becomes the published version.
ALTER TABLE pages ADD COLUMN requires_approval boolean NOT NULL DEFAULT false;

-- Who may approve. No rows means the space admins.
CREATE TABLE page_approvers (
    page_id        uuid NOT NULL REFERENCES pages (id) ON DELETE CASCADE,
    principal_type text NOT NULL CHECK (principal_type IN ('user', 'group')),
    principal_id   uuid NOT NULL,
    PRIMARY KEY (page_id, principal_type, principal_id)
);

-- At most one draft per page, waiting for a decision or sent back.
CREATE TABLE page_drafts (
    page_id          uuid        PRIMARY KEY REFERENCES pages (id) ON DELETE CASCADE,
    title            text        NOT NULL,
    body             jsonb       NOT NULL,
    body_text        text        NOT NULL,
    author_id        uuid        REFERENCES users (id) ON DELETE SET NULL,
    base_version     integer     NOT NULL,
    state            text        NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'rejected')),
    decided_by       uuid        REFERENCES users (id) ON DELETE SET NULL,
    decision_comment text        NOT NULL DEFAULT '',
    submitted_at     timestamptz NOT NULL DEFAULT now(),
    decided_at       timestamptz
);
CREATE INDEX page_drafts_pending_idx ON page_drafts (submitted_at) WHERE state = 'pending';

ALTER TABLE page_versions
    ADD COLUMN approved_by uuid REFERENCES users (id) ON DELETE SET NULL,
    ADD COLUMN approved_at timestamptz;

-- +goose Down
ALTER TABLE page_versions DROP COLUMN approved_at, DROP COLUMN approved_by;
DROP TABLE page_drafts;
DROP TABLE page_approvers;
ALTER TABLE pages DROP COLUMN requires_approval;
