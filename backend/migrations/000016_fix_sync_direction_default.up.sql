-- 000016_fix_sync_direction_default.up.sql
-- Corrects the column default for sync_direction from 'inbound' to 'both'.
-- Migration 000007 set the wrong default; any calendars inserted via non-API
-- paths (tests, direct SQL, import flows) silently got 'inbound' instead of
-- 'both'. The API layer has always defaulted to 'both' in Go code, so rows
-- inserted through the API are unaffected.

ALTER TABLE calendars ALTER COLUMN sync_direction SET DEFAULT 'both';
