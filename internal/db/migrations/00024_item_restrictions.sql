-- +goose Up
-- Item visibility (spec section 6): an item type or a single item can be
-- limited to some users and groups. Both levels must allow the caller; space
-- admins always see everything in their space. Custom fields can be limited
-- to groups.
CREATE TABLE item_restrictions (
    id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    item_id        uuid REFERENCES items (id) ON DELETE CASCADE,
    type_id        uuid REFERENCES item_types (id) ON DELETE CASCADE,
    principal_type text NOT NULL CHECK (principal_type IN ('user', 'group')),
    principal_id   uuid NOT NULL,
    CHECK ((item_id IS NULL) <> (type_id IS NULL)),
    UNIQUE NULLS NOT DISTINCT (item_id, type_id, principal_type, principal_id)
);
CREATE INDEX item_restrictions_item_idx ON item_restrictions (item_id) WHERE item_id IS NOT NULL;
CREATE INDEX item_restrictions_type_idx ON item_restrictions (type_id) WHERE type_id IS NOT NULL;

-- Empty means everyone who can see the item sees the field.
ALTER TABLE field_definitions ADD COLUMN restricted_groups uuid[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE field_definitions DROP COLUMN restricted_groups;
DROP TABLE item_restrictions;
