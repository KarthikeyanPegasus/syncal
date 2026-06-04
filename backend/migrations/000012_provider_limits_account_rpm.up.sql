-- Add per-account RPM cap to provider_rate_limits.
-- 0 (default) means "no per-account cap": the tenant-level requests_per_minute
-- check is the authoritative limit.  Set > 0 to re-enable a per-account ceiling.
ALTER TABLE provider_rate_limits
    ADD COLUMN IF NOT EXISTS account_rpm INT NOT NULL DEFAULT 0;
