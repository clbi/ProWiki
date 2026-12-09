-- +goose Up
-- Ideas become a space type: an ideas space holds ideas on the Discovery
-- workflow, scored and screened, and promotes approved ones to delivery
-- work in a product space. Space membership decides who reaches it.
--
-- Ideas so far lived as items of type "idea" in product spaces. They all
-- move into one new ideas space, whose members are the members of the
-- spaces they came from (highest role wins). Moved ideas get new keys; the
-- old ones (PROD-12) keep leading to them through item_key_aliases.
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors', 'crm', 'ideas'));

-- An item's former key, kept when an item moved to another space.
CREATE TABLE item_key_aliases (
    space_key text   NOT NULL,
    number    bigint NOT NULL,
    item_id   uuid   NOT NULL REFERENCES items (id) ON DELETE CASCADE,
    PRIMARY KEY (space_key, number)
);
CREATE INDEX item_key_aliases_item_idx ON item_key_aliases (item_id);

-- Discovery workflows of the idea types in product spaces, removed below
-- once unused.
CREATE TEMP TABLE idea_workflows AS
    SELECT DISTINCT t.workflow_id AS id FROM item_types t JOIN spaces s ON s.id = t.space_id
    WHERE t.key = 'idea' AND s.type <> 'ideas';

-- +goose StatementBegin
DO $$
DECLARE
    sid      uuid;
    k        text;
    creator  uuid;
    tid      uuid;
    oldwid   uuid;
    wid      uuid;
    taskwid  uuid;
    moved    bigint;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM items i JOIN item_types t ON t.id = i.type_id WHERE t.key = 'idea') THEN
        RETURN;
    END IF;

    CREATE TEMP TABLE idea_sources ON COMMIT DROP AS
        SELECT DISTINCT i.space_id FROM items i JOIN item_types t ON t.id = i.type_id WHERE t.key = 'idea';

    SELECT c.k INTO k FROM unnest(ARRAY['IDEAS', 'IDEA', 'IDEAS2', 'IDEAS3', 'IDEAS4', 'IDEAS5', 'IDEAS6', 'IDEAS7', 'IDEAS8', 'IDEAS9'])
        WITH ORDINALITY AS c (k, n)
        WHERE NOT EXISTS (SELECT 1 FROM spaces s WHERE s.key = c.k) ORDER BY c.n LIMIT 1;
    IF k IS NULL THEN
        k := 'I' || upper(substr(md5(random()::text), 1, 8));
    END IF;

    -- The idea type that moves along is the one with the most ideas; the
    -- others' ideas take it on.
    SELECT t.id, t.workflow_id INTO tid, oldwid FROM item_types t JOIN items i ON i.type_id = t.id
        WHERE t.key = 'idea' GROUP BY t.id ORDER BY count(*) DESC, min(i.created_at) LIMIT 1;
    SELECT s.created_by INTO creator FROM spaces s JOIN item_types t ON t.space_id = s.id WHERE t.id = tid;

    INSERT INTO spaces (key, name, description, type, created_by)
        VALUES (k, 'Ideas', 'Early-phase ideas, scored and screened before they become delivery work.', 'ideas', creator)
        RETURNING id INTO sid;

    INSERT INTO space_members (space_id, principal_type, principal_id, role)
        SELECT DISTINCT ON (m.principal_type, m.principal_id) sid, m.principal_type, m.principal_id, m.role
        FROM space_members m JOIN idea_sources src ON src.space_id = m.space_id
        ORDER BY m.principal_type, m.principal_id, CASE m.role WHEN 'admin' THEN 3 WHEN 'editor' THEN 2 ELSE 1 END DESC;

    -- A Task type on its own simple workflow, for the DPIA and security
    -- review tasks the screening creates.
    INSERT INTO workflows (space_id, name) VALUES (sid, 'Simple') RETURNING id INTO taskwid;
    INSERT INTO statuses (workflow_id, name, category, position) VALUES
        (taskwid, 'To do', 'todo', 0), (taskwid, 'In progress', 'in_progress', 1), (taskwid, 'Done', 'done', 2);
    INSERT INTO transitions (workflow_id, to_status_id) SELECT taskwid, id FROM statuses WHERE workflow_id = taskwid;
    INSERT INTO item_types (space_id, key, name, color, workflow_id, position)
        VALUES (sid, 'task', 'Task', 'slate', taskwid, 0);

    -- A copy of the idea type's workflow (it may be shared with other types
    -- in its space), with its statuses and transitions.
    INSERT INTO workflows (space_id, name) SELECT sid, name FROM workflows WHERE id = oldwid RETURNING id INTO wid;
    INSERT INTO statuses (workflow_id, name, category, position, wip_limit)
        SELECT wid, name, category, position, wip_limit FROM statuses WHERE workflow_id = oldwid;
    INSERT INTO transitions (workflow_id, from_status_id, to_status_id, name, required_role, required_fields)
        SELECT wid, nf.id, nt.id, tr.name, tr.required_role, tr.required_fields
        FROM transitions tr
        JOIN statuses ot ON ot.id = tr.to_status_id
        JOIN statuses nt ON nt.workflow_id = wid AND lower(nt.name) = lower(ot.name)
        LEFT JOIN statuses ofr ON ofr.id = tr.from_status_id
        LEFT JOIN statuses nf ON nf.workflow_id = wid AND lower(nf.name) = lower(ofr.name)
        WHERE tr.workflow_id = oldwid;

    UPDATE item_types SET space_id = sid, workflow_id = wid, position = 1 WHERE id = tid;

    -- Move the ideas, numbered in the order they were created, keeping their
    -- old keys as aliases. A status the new workflow lacks becomes its first.
    CREATE TEMP TABLE idea_moves ON COMMIT DROP AS
        SELECT i.id, s.key AS old_key, i.number AS old_number, i.type_id AS old_type,
               row_number() OVER (ORDER BY i.created_at, i.id) AS number,
               coalesce(
                   (SELECT ns.id FROM statuses os JOIN statuses ns ON ns.workflow_id = wid AND lower(ns.name) = lower(os.name) WHERE os.id = i.status_id),
                   (SELECT ns.id FROM statuses ns WHERE ns.workflow_id = wid ORDER BY ns.position, ns.name LIMIT 1)) AS status_id
        FROM items i JOIN item_types t ON t.id = i.type_id JOIN spaces s ON s.id = i.space_id
        WHERE (t.key = 'idea' AND t.space_id <> sid) OR t.id = tid;

    INSERT INTO item_key_aliases (space_key, number, item_id) SELECT old_key, old_number, id FROM idea_moves;
    UPDATE items i SET space_id = sid, number = m.number, type_id = tid, status_id = m.status_id,
            parent_id = CASE WHEN i.parent_id IN (SELECT id FROM idea_moves) THEN i.parent_id END
        FROM idea_moves m WHERE i.id = m.id;
    UPDATE attachments a SET space_id = sid FROM idea_moves m WHERE a.item_id = m.id;
    SELECT count(*) INTO moved FROM idea_moves;
    UPDATE spaces SET item_seq = moved WHERE id = sid;

    -- Recurring ideas follow.
    UPDATE recurrences r SET space_id = sid, type_id = tid
        FROM item_types t WHERE r.type_id = t.id AND t.key = 'idea' AND t.space_id <> sid;
END $$;
-- +goose StatementEnd

-- Product spaces no longer have ideas: unused idea types outside ideas
-- spaces go, with their Discovery workflows.
DELETE FROM item_types t USING spaces s WHERE s.id = t.space_id AND t.key = 'idea' AND s.type <> 'ideas'
    AND NOT EXISTS (SELECT 1 FROM items i WHERE i.type_id = t.id)
    AND NOT EXISTS (SELECT 1 FROM recurrences r WHERE r.type_id = t.id);
DELETE FROM workflows w WHERE w.id IN (SELECT id FROM idea_workflows)
    AND NOT EXISTS (SELECT 1 FROM item_types t WHERE t.workflow_id = w.id)
    AND NOT EXISTS (SELECT 1 FROM items i JOIN statuses st ON st.id = i.status_id WHERE st.workflow_id = w.id);
DROP TABLE idea_workflows;

-- +goose Down
-- Ideas spaces become general spaces; their ideas stay in them.
DROP TABLE item_key_aliases;
UPDATE spaces SET type = 'general' WHERE type = 'ideas';
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors', 'crm'));
