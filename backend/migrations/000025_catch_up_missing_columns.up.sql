-- 000025_catch_up_missing_columns.up.sql
--
-- Catch-up migration for volumes where the migration bootstrap incorrectly
-- marked migrations 015-024 as applied without executing them. This occurs
-- when docker-compose pre-seeds the DB with init scripts (migrations 001-014)
-- and coreSchemaExists() sees the tenants table and skips the remaining files.
--
-- Every statement uses IF NOT EXISTS / idempotent form so it is safe to apply
-- whether or not the schema changes already exist.

-- ── from 000015_sync_inbound_timestamps ──────────────────────────────────────
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS last_inbound_at  TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS last_outbound_at TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS idx_events_pending_inbound
    ON events(calendar_id, sync_state)
    WHERE sync_state = 'pending_inbound';

-- ── from 000016_fix_sync_direction_default ────────────────────────────────────
ALTER TABLE calendars ALTER COLUMN sync_direction SET DEFAULT 'both';

-- ── from 000017_sync_token_text ───────────────────────────────────────────────
ALTER TABLE calendars ALTER COLUMN sync_token TYPE TEXT;

-- ── from 000018_event_id_text ─────────────────────────────────────────────────
ALTER TABLE events ALTER COLUMN provider_event_id   TYPE TEXT;
ALTER TABLE events ALTER COLUMN recurring_event_id  TYPE TEXT;

-- ── from 000019_rbac ─────────────────────────────────────────────────────────
CREATE TABLE IF NOT EXISTS rbac (
    id            SERIAL PRIMARY KEY,
    user_email    TEXT        NOT NULL,
    tenant_id     TEXT        NOT NULL,
    role          TEXT        NOT NULL DEFAULT 'user',
    permissions   TEXT[]      NOT NULL DEFAULT '{}',
    last_activity TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_email, tenant_id)
);

-- ── from 000020_schema_enhancements ──────────────────────────────────────────
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS is_all_day        BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS date_only_start   DATE,
    ADD COLUMN IF NOT EXISTS date_only_end     DATE,
    ADD COLUMN IF NOT EXISTS exdate            TEXT,
    ADD COLUMN IF NOT EXISTS recurrence_id     TEXT,
    ADD COLUMN IF NOT EXISTS organizer_email   TEXT,
    ADD COLUMN IF NOT EXISTS conference_url    TEXT,
    ADD COLUMN IF NOT EXISTS color             TEXT,
    ADD COLUMN IF NOT EXISTS visibility        TEXT NOT NULL DEFAULT 'default',
    ADD COLUMN IF NOT EXISTS tenant_id         UUID REFERENCES tenants(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_events_tenant
    ON events(tenant_id) WHERE tenant_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_events_all_day
    ON events(calendar_id, date_only_start) WHERE is_all_day = TRUE;
CREATE INDEX IF NOT EXISTS idx_events_organizer
    ON events(organizer_email) WHERE organizer_email IS NOT NULL;

ALTER TABLE tenant_webhooks
    ADD COLUMN IF NOT EXISTS next_retry_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS circuit_open  BOOLEAN NOT NULL DEFAULT FALSE;

ALTER TABLE tenant_webhooks
    ALTER COLUMN event_types
    SET DEFAULT ARRAY['event.created','event.updated','event.deleted','calendar.synced'];

UPDATE tenant_webhooks
SET event_types = array_append(event_types, 'calendar.synced')
WHERE NOT ('calendar.synced' = ANY(event_types));

CREATE INDEX IF NOT EXISTS idx_tenant_webhooks_retry
    ON tenant_webhooks(next_retry_at)
    WHERE active = TRUE AND circuit_open = FALSE AND next_retry_at IS NOT NULL;

ALTER TABLE sync_logs
    ADD COLUMN IF NOT EXISTS trigger_reason TEXT;

CREATE TABLE IF NOT EXISTS sync_logs_partitioned (
    id            UUID        NOT NULL DEFAULT uuid_generate_v4(),
    calendar_id   UUID        NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
    sync_type     VARCHAR(50) NOT NULL,
    status        VARCHAR(50) NOT NULL,
    duration_ms   INT         NOT NULL,
    events_synced INT         NOT NULL DEFAULT 0,
    error_message TEXT,
    trigger_reason TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
) PARTITION BY RANGE (created_at);

CREATE TABLE IF NOT EXISTS sync_logs_2026_05 PARTITION OF sync_logs_partitioned FOR VALUES FROM ('2026-05-01') TO ('2026-06-01');
CREATE TABLE IF NOT EXISTS sync_logs_2026_06 PARTITION OF sync_logs_partitioned FOR VALUES FROM ('2026-06-01') TO ('2026-07-01');
CREATE TABLE IF NOT EXISTS sync_logs_2026_07 PARTITION OF sync_logs_partitioned FOR VALUES FROM ('2026-07-01') TO ('2026-08-01');
CREATE TABLE IF NOT EXISTS sync_logs_2026_08 PARTITION OF sync_logs_partitioned FOR VALUES FROM ('2026-08-01') TO ('2026-09-01');
CREATE TABLE IF NOT EXISTS sync_logs_2026_09 PARTITION OF sync_logs_partitioned FOR VALUES FROM ('2026-09-01') TO ('2026-10-01');
CREATE TABLE IF NOT EXISTS sync_logs_2026_10 PARTITION OF sync_logs_partitioned FOR VALUES FROM ('2026-10-01') TO ('2026-11-01');
CREATE TABLE IF NOT EXISTS sync_logs_2026_11 PARTITION OF sync_logs_partitioned FOR VALUES FROM ('2026-11-01') TO ('2026-12-01');
CREATE TABLE IF NOT EXISTS sync_logs_2026_12 PARTITION OF sync_logs_partitioned FOR VALUES FROM ('2026-12-01') TO ('2027-01-01');

CREATE INDEX IF NOT EXISTS idx_slp_calendar ON sync_logs_partitioned(calendar_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_slp_status   ON sync_logs_partitioned(status, created_at DESC);

ALTER TABLE provider_rate_limits
    ADD COLUMN IF NOT EXISTS today_count    INT  NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_day_reset DATE NOT NULL DEFAULT CURRENT_DATE;

CREATE TABLE IF NOT EXISTS webhook_delivery_log (
    id          UUID        PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id   UUID        NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    webhook_url TEXT        NOT NULL,
    event_type  TEXT        NOT NULL,
    payload     JSONB       NOT NULL,
    delivery_id UUID        NOT NULL DEFAULT uuid_generate_v4(),
    attempt     INT         NOT NULL DEFAULT 1,
    status      TEXT        NOT NULL DEFAULT 'pending',
    http_status INT,
    next_retry_at    TIMESTAMPTZ,
    delivered_at     TIMESTAMPTZ,
    error_message    TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_wdl_tenant_status ON webhook_delivery_log(tenant_id, status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_wdl_pending       ON webhook_delivery_log(next_retry_at) WHERE status = 'pending';

ALTER TABLE dead_letters
    ADD COLUMN IF NOT EXISTS expires_at TIMESTAMPTZ DEFAULT (NOW() + INTERVAL '30 days');

UPDATE dead_letters SET expires_at = created_at + INTERVAL '30 days' WHERE expires_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_dead_letters_expiry ON dead_letters(expires_at);

-- ── from 000021_provider_times ────────────────────────────────────────────────
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS provider_start_time TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS provider_end_time   TIMESTAMPTZ;

-- ── from 000022_webhook_notified_at ───────────────────────────────────────────
ALTER TABLE events
    ADD COLUMN IF NOT EXISTS webhook_notified_at TIMESTAMPTZ;

-- ── from 000023_webhook_delivery_retry ────────────────────────────────────────
ALTER TABLE webhook_delivery_log
    ADD COLUMN IF NOT EXISTS signing_secret_snapshot TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS attempt_count           INT  NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_wdl_retry
    ON webhook_delivery_log(next_retry_at)
    WHERE status = 'pending' AND next_retry_at IS NOT NULL;

UPDATE webhook_delivery_log SET attempt_count = 5 WHERE status = 'failed';

-- ── from 000024_encrypt_webhook_secrets ───────────────────────────────────────
ALTER TABLE tenant_webhooks
    ADD COLUMN IF NOT EXISTS encrypted_signing_secret BYTEA;

CREATE INDEX IF NOT EXISTS idx_twh_needs_encryption
    ON tenant_webhooks(id)
    WHERE encrypted_signing_secret IS NULL AND signing_secret != '';
