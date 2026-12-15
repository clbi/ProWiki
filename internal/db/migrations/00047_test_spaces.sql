-- +goose Up
-- Test management spaces (package testmgmt): test cases with step-by-step
-- scripts, test cycles that execute them, results per step, defects found
-- while testing, and coverage of the stories and requirements they test.
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors', 'crm', 'ideas', 'test'));

-- A test case "tests" a story, requirement or any other item.
ALTER TABLE item_links DROP CONSTRAINT item_links_type_check;
ALTER TABLE item_links ADD CONSTRAINT item_links_type_check
    CHECK (type IN ('blocks', 'relates_to', 'duplicates', 'mitigates', 'implements', 'evidence_for', 'contract_for', 'tests'));

-- The script of a test case: steps in order, each an action, its test
-- data and the expected result.
CREATE TABLE test_steps (
    id       uuid    PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id  uuid    NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    position integer NOT NULL,
    action   text    NOT NULL,
    data     text    NOT NULL DEFAULT '',
    expected text    NOT NULL DEFAULT ''
);
CREATE INDEX test_steps_item_idx ON test_steps (item_id, position);

-- A test case in a test cycle and the result of executing it. steps holds
-- the script as it was executed, with a result per step; it is empty until
-- the first result is recorded.
CREATE TABLE test_runs (
    id          uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    cycle_id    uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    case_id     uuid        NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    position    integer     NOT NULL DEFAULT 0,
    status      text        NOT NULL DEFAULT 'not_executed'
        CHECK (status IN ('not_executed', 'in_progress', 'pass', 'fail', 'blocked')),
    assignee_id uuid        REFERENCES users (id) ON DELETE SET NULL,
    executed_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    executed_at timestamptz,
    environment text        NOT NULL DEFAULT '',
    comment     text        NOT NULL DEFAULT '',
    steps       jsonb       NOT NULL DEFAULT '[]',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (cycle_id, case_id)
);
CREATE INDEX test_runs_case_idx ON test_runs (case_id, executed_at DESC);

-- Defects (bugs) raised from or linked to a run.
CREATE TABLE test_run_defects (
    run_id  uuid NOT NULL REFERENCES test_runs (id) ON DELETE CASCADE,
    item_id uuid NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    PRIMARY KEY (run_id, item_id)
);
CREATE INDEX test_run_defects_item_idx ON test_run_defects (item_id);

-- +goose Down
DROP TABLE test_run_defects;
DROP TABLE test_runs;
DROP TABLE test_steps;
DELETE FROM item_links WHERE type = 'tests';
ALTER TABLE item_links DROP CONSTRAINT item_links_type_check;
ALTER TABLE item_links ADD CONSTRAINT item_links_type_check
    CHECK (type IN ('blocks', 'relates_to', 'duplicates', 'mitigates', 'implements', 'evidence_for', 'contract_for'));
UPDATE spaces SET type = 'general' WHERE type = 'test';
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors', 'crm', 'ideas'));
