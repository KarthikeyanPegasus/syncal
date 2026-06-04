-- Track the provider's authoritative start/end times separately from the
-- tenant-canonical start_time/end_time. These are written on every inbound sync
-- so the API can return the real provider value without a live API call.
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS provider_start_time TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS provider_end_time   TIMESTAMPTZ;
