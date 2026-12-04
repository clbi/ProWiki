-- +goose Up
-- Recurring work, annual wheel and control tests (backlog G-07..G-09, spec 5.4).

CREATE TABLE recurrences (
    id              uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    space_id        uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    title           text        NOT NULL CHECK (title <> ''),
    description     text        NOT NULL DEFAULT '',
    type_id         uuid        NOT NULL REFERENCES item_types (id) ON DELETE CASCADE,
    category        text        NOT NULL DEFAULT '',
    rrule           text        NOT NULL,
    start_date      date        NOT NULL,
    lead_days       int         NOT NULL DEFAULT 14 CHECK (lead_days BETWEEN 0 AND 365),
    owner_id        uuid        REFERENCES users (id) ON DELETE SET NULL,
    priority        text        NOT NULL DEFAULT 'medium',
    active          boolean     NOT NULL DEFAULT true,
    -- Set for control tests: the control whose test items this creates.
    control_id      uuid        UNIQUE REFERENCES controls (id) ON DELETE CASCADE,
    -- Latest due date items have been created for.
    generated_until date,
    created_by      uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX recurrences_space ON recurrences (space_id);

-- One row per created item, so history per occurrence is kept.
CREATE TABLE recurrence_occurrences (
    recurrence_id uuid        NOT NULL REFERENCES recurrences (id) ON DELETE CASCADE,
    due_date      date        NOT NULL,
    item_id       uuid        REFERENCES items (id) ON DELETE SET NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (recurrence_id, due_date)
);

CREATE INDEX recurrence_occurrences_item ON recurrence_occurrences (item_id);

-- +goose Down
DROP TABLE recurrence_occurrences;
DROP TABLE recurrences;
