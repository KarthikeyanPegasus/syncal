-- Extend provider_rate_limits with the remaining configurable caps.
-- 0 means "no limit configured" (unlimited) for all new columns.
ALTER TABLE provider_rate_limits
    ADD COLUMN IF NOT EXISTS max_accounts              INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS max_concurrent_syncs      INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS user_project_max_req_min  INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS user_project_max_concurrent INT NOT NULL DEFAULT 0;
