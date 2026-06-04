-- Tracks when the last event.inbound.* webhook was dispatched for an event.
-- NULL means never notified. Used to prevent re-notifying unchanged pending_inbound
-- events on every subsequent sync.
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS webhook_notified_at TIMESTAMPTZ;
