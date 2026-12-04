-- +goose Up
-- Management system templates (backlog G-11, spec 5.5): item types can give
-- new items a due date a number of days out, such as 3 days (72 hours) to
-- notify a personal data breach or 30 days to answer a data subject request.
ALTER TABLE item_types ADD COLUMN due_in_days integer NOT NULL DEFAULT 0 CHECK (due_in_days BETWEEN 0 AND 365);
-- Which template a space was created from, for display and later upgrades.
ALTER TABLE spaces ADD COLUMN template text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE spaces DROP COLUMN template;
ALTER TABLE item_types DROP COLUMN due_in_days;
