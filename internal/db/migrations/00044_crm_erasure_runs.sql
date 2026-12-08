-- +goose Up
-- Erasures count the assistant runs they scrubbed apart from the CRM
-- records, which texts_scrubbed counts.
ALTER TABLE crm_erasures ADD COLUMN assistant_runs_scrubbed integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE crm_erasures DROP COLUMN assistant_runs_scrubbed;
