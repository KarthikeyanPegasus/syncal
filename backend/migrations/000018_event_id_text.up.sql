-- 000018_event_id_text.up.sql
-- Google (and other providers) can return event IDs that exceed VARCHAR(255).
-- Saasstack / Appointy compound IDs in particular are hex-encoded and can be
-- several hundred characters long. Widen both columns to TEXT.
ALTER TABLE events ALTER COLUMN provider_event_id TYPE TEXT;
ALTER TABLE events ALTER COLUMN recurring_event_id TYPE TEXT;
