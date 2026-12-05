-- +goose Up
-- Reporting: any signed-in member may report an item of a reportable type,
-- such as a security incident, without access to the space. Fields marked
-- on_report are asked for in the report form. Members of the notify group
-- (or the space admins, when no group is set) are told about new items.
ALTER TABLE item_types
    ADD COLUMN reporting       boolean NOT NULL DEFAULT false,
    ADD COLUMN notify_group_id uuid REFERENCES groups (id) ON DELETE SET NULL;
ALTER TABLE field_definitions
    ADD COLUMN on_report boolean NOT NULL DEFAULT false;

-- Spaces made from the ISMS and PIMS templates get reporting of incidents
-- and personal data breaches, with the fields the templates now ask for.
UPDATE item_types t SET reporting = true FROM spaces s
WHERE s.id = t.space_id AND ((s.template = 'isms' AND t.key = 'incident') OR (s.template = 'pims' AND t.key = 'breach'));

INSERT INTO field_definitions (item_type_id, key, name, type, options, position)
SELECT t.id, 'incident_type', 'Incident type', 'select',
    ARRAY['Phishing', 'Malware', 'Lost or stolen device', 'Unauthorised access', 'Data leak', 'Service outage', 'Physical', 'Other'], -1
FROM item_types t JOIN spaces s ON s.id = t.space_id
WHERE s.template = 'isms' AND t.key = 'incident'
    AND NOT EXISTS (SELECT 1 FROM field_definitions f WHERE f.item_type_id = t.id AND f.key = 'incident_type');

INSERT INTO field_definitions (item_type_id, key, name, type, position)
SELECT t.id, 'affected_assets', 'Affected systems or assets', 'text',
    -- Same position as "Personal data involved?", so it sorts just before it.
    coalesce((SELECT f.position FROM field_definitions f WHERE f.item_type_id = t.id AND f.key = 'personal_data'), 99)
FROM item_types t JOIN spaces s ON s.id = t.space_id
WHERE s.template = 'isms' AND t.key = 'incident'
    AND NOT EXISTS (SELECT 1 FROM field_definitions f WHERE f.item_type_id = t.id AND f.key = 'affected_assets');

UPDATE field_definitions f SET on_report = true FROM item_types t, spaces s
WHERE t.id = f.item_type_id AND s.id = t.space_id AND (
    (s.template = 'isms' AND t.key = 'incident' AND f.key IN ('incident_type', 'severity', 'detected_on', 'affected_assets', 'personal_data')) OR
    (s.template = 'pims' AND t.key = 'breach' AND f.key IN ('aware_on', 'records_affected', 'data_categories')));

-- +goose Down
ALTER TABLE field_definitions DROP COLUMN on_report;
ALTER TABLE item_types DROP COLUMN reporting, DROP COLUMN notify_group_id;
