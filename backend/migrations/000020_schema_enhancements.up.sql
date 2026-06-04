-- 000020_schema_enhancements.up.sql
-- Implements fixes from ARCHITECTURE_REVIEW.md:
--   TZ-1:    is_all_day + date_only for all-day events
--   SYNC-1:  exdate column for EXDATE storage
--   GOOGLE-2: recurrence_id (RECURRENCE-ID override date)
--   DATA:    organizer_email, conference_url, event color, visibility
--   NTH-11:  tenant_id denormalized on events for future sharding
--   NTH-14/SCALE-2: sync_logs partitioned by month

-- ── events table enhancements ──────────────────────────────────────────────
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS is_all_day        BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS date_only_start   DATE,           -- set when is_all_day=true
    ADD COLUMN IF NOT EXISTS date_only_end     DATE,           -- set when is_all_day=true
    ADD COLUMN IF NOT EXISTS exdate            TEXT,           -- raw EXDATE/RDATE lines, newline-separated
    ADD COLUMN IF NOT EXISTS recurrence_id     TEXT,           -- RECURRENCE-ID value (exception override date)
    ADD COLUMN IF NOT EXISTS organizer_email   TEXT,           -- event organizer
    ADD COLUMN IF NOT EXISTS conference_url    TEXT,           -- Google Meet / Teams / Zoom URL
    ADD COLUMN IF NOT EXISTS color             TEXT,           -- provider color name/ID
    ADD COLUMN IF NOT EXISTS visibility        TEXT NOT NULL DEFAULT 'default', -- public|private|confidential|default
    ADD COLUMN IF NOT EXISTS tenant_id         UUID REFERENCES tenants(id) ON DELETE SET NULL;

-- Backfill tenant_id from accounts → calendars chain (best-effort)
UPDATE events e
SET tenant_id = a.tenant_id
FROM calendars c
JOIN accounts a ON c.account_id = a.id
WHERE e.calendar_id = c.id
  AND a.tenant_id IS NOT NULL
  AND e.tenant_id IS NULL;

CREATE INDEX IF NOT EXISTS idx_events_tenant      ON events(tenant_id) WHERE tenant_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_events_all_day     ON events(calendar_id, date_only_start) WHERE is_all_day = TRUE;
CREATE INDEX IF NOT EXISTS idx_events_organizer   ON events(organizer_email) WHERE organizer_email IS NOT NULL;

-- CHECK constraint: when is_all_day=true, date_only_start must be set
ALTER TABLE events
    ADD CONSTRAINT chk_events_all_day_date
        CHECK (NOT is_all_day OR date_only_start IS NOT NULL);

-- ── calendars: enforce non-empty timezone ─────────────────────────────────
-- Backfill any rows with empty/null timezone before adding the constraint,
-- otherwise ALTER TABLE will reject the constraint on existing data.
UPDATE calendars SET timezone = 'UTC' WHERE timezone IS NULL OR timezone = '';

ALTER TABLE calendars
    ADD CONSTRAINT chk_calendars_timezone_nonempty
        CHECK (timezone IS NOT NULL AND timezone <> '');

-- ── attendees: email case normalization ──────────────────────────────────
-- Lowercase existing attendee emails to match canonical.go
UPDATE attendees SET email = LOWER(email) WHERE email <> LOWER(email);

-- ── tenant_webhooks: add retry bookkeeping + fix default event_types ─────
-- 'calendar.synced' is the event fired by SyncCalendarMailboxActivity on every
-- successful inbound sync. It was missing from the default subscription list,
-- so inbound notifications were silently dropped for all existing webhooks.
ALTER TABLE tenant_webhooks
    ADD COLUMN IF NOT EXISTS next_retry_at   TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS circuit_open    BOOLEAN NOT NULL DEFAULT FALSE;

-- Update the column default so new webhooks subscribe to calendar.synced.
ALTER TABLE tenant_webhooks
    ALTER COLUMN event_types
    SET DEFAULT ARRAY['event.created','event.updated','event.deleted','calendar.synced'];

-- Backfill existing rows: append calendar.synced if not already present.
UPDATE tenant_webhooks
SET event_types = array_append(event_types, 'calendar.synced')
WHERE NOT ('calendar.synced' = ANY(event_types));

CREATE INDEX IF NOT EXISTS idx_tenant_webhooks_retry
    ON tenant_webhooks(next_retry_at)
    WHERE active = TRUE AND circuit_open = FALSE AND next_retry_at IS NOT NULL;

-- ── sync_logs: add trigger_reason + prepare for partitioning ─────────────
ALTER TABLE sync_logs
    ADD COLUMN IF NOT EXISTS trigger_reason TEXT; -- 'token_expired'|'manual'|'webhook'|'safety_poll'

-- sync_logs partitioned copy (new data goes here; old rows stay in sync_logs legacy)
-- Partitioning by month keeps index sizes manageable at 10K+ users.
CREATE TABLE IF NOT EXISTS sync_logs_partitioned (
    id           UUID         NOT NULL DEFAULT uuid_generate_v4(),
    calendar_id  UUID         NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
    sync_type    VARCHAR(50)  NOT NULL,
    status       VARCHAR(50)  NOT NULL,
    duration_ms  INT          NOT NULL,
    events_synced INT         NOT NULL DEFAULT 0,
    error_message TEXT,
    trigger_reason TEXT,
    created_at   TIMESTAMPTZ  NOT NULL DEFAULT NOW()
) PARTITION BY RANGE (created_at);

CREATE TABLE IF NOT EXISTS sync_logs_2026_05
    PARTITION OF sync_logs_partitioned
    FOR VALUES FROM ('2026-05-01') TO ('2026-06-01');

CREATE TABLE IF NOT EXISTS sync_logs_2026_06
    PARTITION OF sync_logs_partitioned
    FOR VALUES FROM ('2026-06-01') TO ('2026-07-01');

CREATE TABLE IF NOT EXISTS sync_logs_2026_07
    PARTITION OF sync_logs_partitioned
    FOR VALUES FROM ('2026-07-01') TO ('2026-08-01');

CREATE TABLE IF NOT EXISTS sync_logs_2026_08
    PARTITION OF sync_logs_partitioned
    FOR VALUES FROM ('2026-08-01') TO ('2026-09-01');

CREATE TABLE IF NOT EXISTS sync_logs_2026_09
    PARTITION OF sync_logs_partitioned
    FOR VALUES FROM ('2026-09-01') TO ('2026-10-01');

CREATE TABLE IF NOT EXISTS sync_logs_2026_10
    PARTITION OF sync_logs_partitioned
    FOR VALUES FROM ('2026-10-01') TO ('2026-11-01');

CREATE TABLE IF NOT EXISTS sync_logs_2026_11
    PARTITION OF sync_logs_partitioned
    FOR VALUES FROM ('2026-11-01') TO ('2026-12-01');

CREATE TABLE IF NOT EXISTS sync_logs_2026_12
    PARTITION OF sync_logs_partitioned
    FOR VALUES FROM ('2026-12-01') TO ('2027-01-01');

CREATE INDEX IF NOT EXISTS idx_slp_calendar ON sync_logs_partitioned(calendar_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_slp_status   ON sync_logs_partitioned(status, created_at DESC);

-- ── provider_rate_limits: per-day enforcement column already exists ────────
-- requests_per_day already in 000009 migration.
-- Add last_day_reset and today_count for daily counter tracking.
ALTER TABLE provider_rate_limits
    ADD COLUMN IF NOT EXISTS today_count    INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_day_reset DATE NOT NULL DEFAULT CURRENT_DATE;

-- ── webhook delivery log for retry queue ──────────────────────────────────
CREATE TABLE IF NOT EXISTS webhook_delivery_log (
    id               UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id        UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    webhook_url      TEXT        NOT NULL,
    event_type       TEXT        NOT NULL,
    payload          JSONB       NOT NULL,
    delivery_id      UUID        NOT NULL DEFAULT uuid_generate_v4(),
    attempt          INT         NOT NULL DEFAULT 1,
    status           TEXT        NOT NULL DEFAULT 'pending', -- pending|delivered|failed
    http_status      INT,
    next_retry_at    TIMESTAMPTZ,
    delivered_at     TIMESTAMPTZ,
    error_message    TEXT,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_wdl_tenant_status ON webhook_delivery_log(tenant_id, status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_wdl_pending       ON webhook_delivery_log(next_retry_at)
    WHERE status = 'pending';

-- ── dead_letters: add TTL support ─────────────────────────────────────────
-- GENERATED ALWAYS AS is rejected for TIMESTAMPTZ (stable, not immutable).
-- Use a plain column with a DEFAULT so new inserts get expiry automatically,
-- and backfill existing rows from their created_at value.
ALTER TABLE dead_letters
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ
        DEFAULT (NOW() + INTERVAL '30 days');

UPDATE dead_letters
SET expires_at = created_at + INTERVAL '30 days'
WHERE expires_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_dead_letters_expiry ON dead_letters(expires_at);
