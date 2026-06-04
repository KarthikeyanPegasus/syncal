-- Add environment column to differentiate test vs live API keys
ALTER TABLE tenant_api_keys
  ADD COLUMN IF NOT EXISTS environment VARCHAR(10) NOT NULL DEFAULT 'live';

-- Backfill based on existing key_prefix convention
UPDATE tenant_api_keys SET environment = 'test' WHERE key_prefix LIKE 'cs_test_%';
UPDATE tenant_api_keys SET environment = 'live' WHERE key_prefix LIKE 'cs_live_%';
