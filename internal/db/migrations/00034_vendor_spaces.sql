-- +goose Up
-- Vendor management spaces: a vendor register, assessments and offboarding
-- (seeded by package vendors).
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts', 'vendors'));

-- +goose Down
UPDATE spaces SET type = 'general' WHERE type = 'vendors';
ALTER TABLE spaces DROP CONSTRAINT spaces_type_check;
ALTER TABLE spaces ADD CONSTRAINT spaces_type_check CHECK (type IN ('product', 'management-system', 'team', 'general', 'support', 'contracts'));
