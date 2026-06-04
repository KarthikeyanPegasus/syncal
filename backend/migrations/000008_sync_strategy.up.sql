ALTER TABLE tenants  ADD COLUMN IF NOT EXISTS default_sync_strategy VARCHAR(20) NOT NULL DEFAULT 'fcfs';
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS sync_strategy        VARCHAR(20);
