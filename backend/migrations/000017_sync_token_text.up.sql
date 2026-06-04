-- 000017_sync_token_text.up.sql
-- Outlook delta links are full URLs and routinely exceed VARCHAR(500).
-- Widen sync_token to TEXT (unlimited length, same storage cost for short values).
ALTER TABLE calendars ALTER COLUMN sync_token TYPE TEXT;
