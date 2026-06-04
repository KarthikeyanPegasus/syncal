-- 000013_sync_cache_layer.up.sql
-- Adds hash-based idempotency tracking and conflict detection to the events and
-- calendars tables, enabling the cache-layer sync strategy described in
-- sync_cache_strategy.md.

-- Sync state machine values: 'synced' | 'pending_outbound' | 'pending_inbound' | 'conflict'
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS canonical_hash     VARCHAR(64),
    ADD COLUMN IF NOT EXISTS last_inbound_hash  VARCHAR(64),
    ADD COLUMN IF NOT EXISTS last_outbound_hash VARCHAR(64),
    ADD COLUMN IF NOT EXISTS sync_state         VARCHAR(20) NOT NULL DEFAULT 'synced';

-- Fast lookup of all conflicted events for a calendar (for conflict_count recompute
-- and for the conflicts list API endpoint).
CREATE INDEX IF NOT EXISTS idx_events_sync_state
    ON events(calendar_id, sync_state)
    WHERE sync_state = 'conflict';

-- conflict_count: denormalised counter kept in sync at the end of each inbound/outbound
-- cycle so the calendar list endpoint can surface it cheaply without a COUNT query.
-- bootstrapped: flips to TRUE after the first successful full sync completes, which
-- triggers the rate-limit tier collapse (initial-sync 30% dissolved into dynamic split).
ALTER TABLE calendars
    ADD COLUMN IF NOT EXISTS conflict_count INT     NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS bootstrapped   BOOLEAN NOT NULL DEFAULT FALSE;
