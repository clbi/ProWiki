-- +goose Up

-- Discovery (P-20): scoring models on item types, screening questions that
-- create follow-up work, and promotion of ideas to delivery items.

-- Scoring model of a type, e.g. {"model":"rice","inputs":{"reach":"reach",...}}.
-- NULL means the type is not scored.
ALTER TABLE item_types ADD COLUMN scoring jsonb;

ALTER TABLE field_definitions DROP CONSTRAINT field_definitions_type_check;
ALTER TABLE field_definitions ADD CONSTRAINT field_definitions_type_check
    CHECK (type IN ('text', 'number', 'select', 'multi_select', 'user', 'date', 'url', 'rating', 'yes_no'));
-- Fields in the 'screening' group are shown as a checklist.
ALTER TABLE field_definitions ADD COLUMN field_group text NOT NULL DEFAULT '' CHECK (field_group IN ('', 'screening'));
-- A yes_no field answered "yes" creates a linked item of this type (in the same space).
ALTER TABLE field_definitions ADD COLUMN creates_type  text NOT NULL DEFAULT '';
ALTER TABLE field_definitions ADD COLUMN creates_title text NOT NULL DEFAULT '';

-- Calculated from the type's scoring model whenever fields change.
ALTER TABLE items ADD COLUMN score double precision;
ALTER TABLE items ADD COLUMN promoted_to uuid REFERENCES items (id) ON DELETE SET NULL;
CREATE INDEX items_score_idx ON items (space_id, score DESC NULLS LAST) WHERE deleted_at IS NULL AND score IS NOT NULL;

-- +goose Down
DROP INDEX items_score_idx;
ALTER TABLE items DROP COLUMN promoted_to;
ALTER TABLE items DROP COLUMN score;
ALTER TABLE field_definitions DROP COLUMN creates_title;
ALTER TABLE field_definitions DROP COLUMN creates_type;
ALTER TABLE field_definitions DROP COLUMN field_group;
ALTER TABLE field_definitions DROP CONSTRAINT field_definitions_type_check;
ALTER TABLE field_definitions ADD CONSTRAINT field_definitions_type_check
    CHECK (type IN ('text', 'number', 'select', 'multi_select', 'user', 'date', 'url', 'rating'));
ALTER TABLE item_types DROP COLUMN scoring;
