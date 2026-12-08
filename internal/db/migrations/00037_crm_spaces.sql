-- +goose Up
-- The sales CRM becomes a space type: each CRM space has its own pipeline,
-- organizations, contacts, deals and activities, and space membership
-- decides who reaches it (viewer reads, editor adds and changes, admin
-- also deletes records and changes the pipeline). The old global CRM moves
-- into one CRM space, whose members are the people who had a CRM role.
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors', 'crm'));

ALTER TABLE crm_stages        ADD COLUMN space_id uuid REFERENCES spaces (id) ON DELETE CASCADE;
ALTER TABLE crm_organizations ADD COLUMN space_id uuid REFERENCES spaces (id) ON DELETE CASCADE;
ALTER TABLE crm_contacts      ADD COLUMN space_id uuid REFERENCES spaces (id) ON DELETE CASCADE;
ALTER TABLE crm_deals         ADD COLUMN space_id uuid REFERENCES spaces (id) ON DELETE CASCADE;
ALTER TABLE crm_activities    ADD COLUMN space_id uuid REFERENCES spaces (id) ON DELETE CASCADE;

-- +goose StatementBegin
DO $$
DECLARE
    sid      uuid;
    k        text;
    creator  uuid;
BEGIN
    IF NOT (EXISTS (SELECT 1 FROM crm_access) OR EXISTS (SELECT 1 FROM crm_organizations)
            OR EXISTS (SELECT 1 FROM crm_contacts) OR EXISTS (SELECT 1 FROM crm_deals)
            OR EXISTS (SELECT 1 FROM crm_activities)) THEN
        -- Nobody used the CRM: the seeded stages belong to no space.
        DELETE FROM crm_stages;
        RETURN;
    END IF;

    SELECT c.k INTO k FROM unnest(ARRAY['CRM', 'SALES', 'CRM2', 'CRM3', 'CRM4', 'CRM5', 'CRM6', 'CRM7', 'CRM8', 'CRM9'])
        WITH ORDINALITY AS c (k, n)
        WHERE NOT EXISTS (SELECT 1 FROM spaces s WHERE s.key = c.k) ORDER BY c.n LIMIT 1;
    IF k IS NULL THEN
        k := 'C' || upper(substr(md5(random()::text), 1, 8));
    END IF;
    SELECT granted_by INTO creator FROM crm_access WHERE granted_by IS NOT NULL ORDER BY granted_at LIMIT 1;

    INSERT INTO spaces (key, name, description, type, created_by)
        VALUES (k, 'Sales CRM', 'Organizations, contacts, deals in a pipeline and activities.', 'crm', creator)
        RETURNING id INTO sid;

    INSERT INTO space_members (space_id, principal_type, principal_id, role)
        SELECT sid, 'user', user_id, CASE role WHEN 'manager' THEN 'admin' ELSE role END FROM crm_access
        ON CONFLICT DO NOTHING;

    UPDATE crm_stages        SET space_id = sid;
    UPDATE crm_organizations SET space_id = sid;
    UPDATE crm_contacts      SET space_id = sid;
    UPDATE crm_deals         SET space_id = sid;
    UPDATE crm_activities    SET space_id = sid;
END $$;
-- +goose StatementEnd

ALTER TABLE crm_stages        ALTER COLUMN space_id SET NOT NULL;
ALTER TABLE crm_organizations ALTER COLUMN space_id SET NOT NULL;
ALTER TABLE crm_contacts      ALTER COLUMN space_id SET NOT NULL;
ALTER TABLE crm_deals         ALTER COLUMN space_id SET NOT NULL;
ALTER TABLE crm_activities    ALTER COLUMN space_id SET NOT NULL;

CREATE INDEX crm_stages_space_idx        ON crm_stages (space_id, position);
CREATE INDEX crm_organizations_space_idx ON crm_organizations (space_id, lower(name));
CREATE INDEX crm_contacts_space_idx      ON crm_contacts (space_id, lower(name));
CREATE INDEX crm_deals_space_idx         ON crm_deals (space_id);
CREATE INDEX crm_activities_space_idx    ON crm_activities (space_id);

DROP TABLE crm_access;

-- +goose Down
CREATE TABLE crm_access (
    user_id    uuid        PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    role       text        NOT NULL CHECK (role IN ('viewer', 'editor', 'manager')),
    granted_by uuid        REFERENCES users (id) ON DELETE SET NULL,
    granted_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO crm_access (user_id, role)
    SELECT DISTINCT ON (m.principal_id) m.principal_id, CASE m.role WHEN 'admin' THEN 'manager' ELSE m.role END
    FROM space_members m JOIN spaces s ON s.id = m.space_id
    WHERE s.type = 'crm' AND m.principal_type = 'user'
    ORDER BY m.principal_id, CASE m.role WHEN 'admin' THEN 3 WHEN 'editor' THEN 2 ELSE 1 END DESC;
ALTER TABLE crm_activities    DROP COLUMN space_id;
ALTER TABLE crm_deals         DROP COLUMN space_id;
ALTER TABLE crm_contacts      DROP COLUMN space_id;
ALTER TABLE crm_organizations DROP COLUMN space_id;
ALTER TABLE crm_stages        DROP COLUMN space_id;
UPDATE spaces SET type = 'general' WHERE type = 'crm';
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors'));
