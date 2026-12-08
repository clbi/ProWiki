-- +goose Up
-- Groups denied access to a space. A deny wins over every grant, direct or
-- through another group; only global admins and superadmins are not
-- affected (see authz.MemberRole).
CREATE TABLE space_denied_groups (
    space_id   uuid        NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    group_id   uuid        NOT NULL REFERENCES groups (id) ON DELETE CASCADE,
    created_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, group_id)
);

CREATE INDEX space_denied_groups_group_idx ON space_denied_groups (group_id);

-- +goose Down
DROP TABLE space_denied_groups;
