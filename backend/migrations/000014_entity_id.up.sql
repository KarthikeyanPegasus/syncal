-- 000014_entity_id.up.sql
-- Renames user_id to entity_id in the accounts table.
-- "entity_id" is the tenant-defined opaque identifier for the end-user or entity
-- on whose behalf the calendar is connected. Tenants choose what this value
-- represents (UUID, email, username, internal record ID, etc.).

ALTER TABLE accounts RENAME COLUMN user_id TO entity_id;

-- Update the index that referenced the old column name if one exists.
DROP INDEX IF EXISTS idx_accounts_user_id;
CREATE INDEX IF NOT EXISTS idx_accounts_entity_id ON accounts(entity_id);
