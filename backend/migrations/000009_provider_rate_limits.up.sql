-- Per-tenant, per-provider API quota configuration.
-- Enforced by SynCal before every outbound provider API call.
-- Defaults (when no row exists): google=60, outlook=100, caldav=30 QPM.
CREATE TABLE IF NOT EXISTS provider_rate_limits (
    id           UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id    UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    provider     VARCHAR(50) NOT NULL,          -- 'google' | 'outlook' | 'caldav'
    requests_per_minute INT NOT NULL DEFAULT 60,
    requests_per_day    INT NOT NULL DEFAULT 10000,
    updated_at   TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, provider)
);
CREATE INDEX IF NOT EXISTS idx_provider_rate_limits ON provider_rate_limits(tenant_id, provider);
