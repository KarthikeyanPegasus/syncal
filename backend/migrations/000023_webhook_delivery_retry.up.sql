-- 000023_webhook_delivery_retry.up.sql
-- Fixes NEW-1 (retry queue status machine), NEW-2 (TOCTOU), NEW-3 (secret snapshot).

-- Store the signing secret that was active at time of delivery so retries
-- use the original key and survive secret rotation (NEW-3 fix).
ALTER TABLE webhook_delivery_log
    ADD COLUMN IF NOT EXISTS signing_secret_snapshot TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS attempt_count            INT  NOT NULL DEFAULT 0;

-- Index for efficient retry sweep: pending rows whose next retry time has passed.
CREATE INDEX IF NOT EXISTS idx_wdl_retry
    ON webhook_delivery_log(next_retry_at)
    WHERE status = 'pending' AND next_retry_at IS NOT NULL;

-- Backfill attempt_count = 1 for rows already marked failed so they are not re-processed.
UPDATE webhook_delivery_log SET attempt_count = 5 WHERE status = 'failed';
