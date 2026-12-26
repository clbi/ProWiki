-- +goose Up
-- Poll spaces (package polls): polls that participants join with a code and
-- answer live or at their own pace, with questions that choose between
-- options, rate them, score a risk on the risk matrix or take free text.
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors', 'crm', 'ideas', 'test', 'polls'));

CREATE TABLE polls (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id    uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    title       text        NOT NULL,
    description text        NOT NULL DEFAULT '',
    -- What participants type to join.
    code        text        NOT NULL UNIQUE,
    state       text        NOT NULL DEFAULT 'draft' CHECK (state IN ('draft', 'open', 'closed')),
    -- live: everyone answers the presenter's current question; self: all
    -- questions at the participant's own pace.
    pace        text        NOT NULL DEFAULT 'live' CHECK (pace IN ('live', 'self')),
    -- space: those who can see the space; signed_in: any signed-in user
    -- who has the code.
    access      text        NOT NULL DEFAULT 'space' CHECK (access IN ('space', 'signed_in')),
    anonymous   boolean     NOT NULL DEFAULT true,
    created_by  uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    opened_at   timestamptz,
    closed_at   timestamptz
);
CREATE INDEX polls_space_idx ON polls (space_id, created_at DESC);

CREATE TABLE poll_questions (
    id           uuid    PRIMARY KEY DEFAULT gen_random_uuid(),
    poll_id      uuid    NOT NULL REFERENCES polls (id) ON DELETE CASCADE,
    position     integer NOT NULL,
    type         text    NOT NULL CHECK (type IN ('choice', 'rating', 'risk', 'text')),
    prompt       text    NOT NULL,
    description  text    NOT NULL DEFAULT '',
    -- choice and rating: [{"id": "a", "text": "..."}]
    options      jsonb   NOT NULL DEFAULT '[]',
    -- choice: how many options one participant may pick.
    max_choices  integer NOT NULL DEFAULT 1,
    -- rating: options are rated 1 to scale_max.
    scale_max    integer NOT NULL DEFAULT 5,
    -- risk: the risk item, and whether its residual risk is scored.
    risk_item_id uuid    REFERENCES items (id) ON DELETE SET NULL,
    residual     boolean NOT NULL DEFAULT false,
    -- The question a live poll is on. Kept here rather than as a reference
    -- from polls, so that backups can restore the tables in order.
    is_current   boolean NOT NULL DEFAULT false,
    -- Results are shown to participants, and voting on the question stops.
    revealed     boolean NOT NULL DEFAULT false,
    -- risk: the score last saved to the risk from this question.
    applied_likelihood integer,
    applied_impact     integer,
    applied_at         timestamptz
);
CREATE INDEX poll_questions_poll_idx ON poll_questions (poll_id, position);
CREATE INDEX poll_questions_risk_idx ON poll_questions (risk_item_id) WHERE risk_item_id IS NOT NULL;

-- A live poll is on at most one question.
CREATE UNIQUE INDEX poll_questions_current_idx ON poll_questions (poll_id) WHERE is_current;

-- One answer per participant and question, also in anonymous polls, so that
-- people can change their answer but not vote twice.
CREATE TABLE poll_votes (
    question_id uuid        NOT NULL REFERENCES poll_questions (id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    answer      jsonb       NOT NULL,
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (question_id, user_id)
);
CREATE INDEX poll_votes_user_idx ON poll_votes (user_id);

-- +goose Down
DROP TABLE poll_votes;
DROP TABLE poll_questions;
DROP TABLE polls;
UPDATE spaces SET type = 'general' WHERE type = 'polls';
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors', 'crm', 'ideas', 'test'));
