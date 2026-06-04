-- 000024_encrypt_webhook_secrets.up.sql
-- SEC-5 FIX: store the webhook signing secret encrypted at rest (AES-256-GCM).
--
-- Strategy (zero-downtime):
--   1. Add encrypted_signing_secret BYTEA alongside the existing plaintext column.
--   2. On startup the app encrypts all plaintext rows atomically (WHERE encrypted IS NULL).
--   3. Reads prefer encrypted_signing_secret; fall back to signing_secret during the
--      brief deploy window before the startup migration completes.
--   4. Once all rows are migrated, signing_secret is zeroed by the app — never dropped,
--      so the column can be used as a rollback signal.
ALTER TABLE tenant_webhooks
    ADD COLUMN IF NOT EXISTS encrypted_signing_secret BYTEA;

-- Index to let the startup migration quickly find un-migrated rows.
CREATE INDEX IF NOT EXISTS idx_twh_needs_encryption
    ON tenant_webhooks(id)
    WHERE encrypted_signing_secret IS NULL AND signing_secret != '';
