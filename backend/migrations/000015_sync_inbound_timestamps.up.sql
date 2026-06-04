-- 000015_sync_inbound_timestamps.up.sql
-- Adds per-event inbound/outbound write timestamps required for:
--   * last_write_wins conflict resolution (compare last_inbound_at vs last_outbound_at)
--   * sync-lag observability (NOW() - last_inbound_at for recently-changed events)

ALTER TABLE events
    ADD COLUMN IF NOT EXISTS last_inbound_at  TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_outbound_at TIMESTAMPTZ;

-- Partial index for fast pending-inbound queries (calendar-level pending list endpoint).
CREATE INDEX IF NOT EXISTS idx_events_pending_inbound
    ON events(calendar_id, sync_state)
    WHERE sync_state = 'pending_inbound';
