-- +goose Up
-- Attachment content can also live in a folder on the server or in a
-- SharePoint or OneDrive document library (ADR 0009). The column records the
-- backend per file, so files can be moved between backends.
ALTER TABLE attachments DROP CONSTRAINT attachments_storage_check;
ALTER TABLE attachments ADD CONSTRAINT attachments_storage_check
    CHECK (storage IN ('db', 'local', 's3', 'sharepoint'));
CREATE INDEX attachments_storage_idx ON attachments (storage, id) WHERE storage <> 'db';

-- +goose Down
DROP INDEX attachments_storage_idx;
ALTER TABLE attachments DROP CONSTRAINT attachments_storage_check;
ALTER TABLE attachments ADD CONSTRAINT attachments_storage_check CHECK (storage IN ('db', 's3'));
