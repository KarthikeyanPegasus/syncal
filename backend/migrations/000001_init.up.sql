-- 000001_init.up.sql - DDL Schema Initialization

-- Enable UUID extension
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- 1. Tenants Table
CREATE TABLE IF NOT EXISTS tenants (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name VARCHAR(255) NOT NULL,
    company_url VARCHAR(255),
    status VARCHAR(50) NOT NULL DEFAULT 'active', -- 'active', 'suspended'
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

-- 2. Tenant API Keys Table (Stripe-like security structure)
CREATE TABLE IF NOT EXISTS tenant_api_keys (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    key_prefix VARCHAR(32) NOT NULL, -- e.g., 'cs_live_a1b2c3' (prefix shown to user)
    hashed_key VARCHAR(64) NOT NULL UNIQUE, -- SHA-256 hash of plaintext key
    name VARCHAR(100) NOT NULL, -- e.g., 'Production API Key'
    scopes VARCHAR(100)[] NOT NULL DEFAULT '{"all"}', -- Fine-grained scopes
    last_used_at TIMESTAMP WITH TIME ZONE,
    expires_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_tenant_api_keys_hash ON tenant_api_keys(hashed_key);

-- 3. Tenant OAuth Configurations (Custom Override Credentials)
CREATE TABLE IF NOT EXISTS tenant_oauth_configs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    provider VARCHAR(50) NOT NULL, -- 'google', 'outlook'
    client_id VARCHAR(255) NOT NULL,
    encrypted_client_secret BYTEA NOT NULL, -- Envelope encrypted
    kms_key_version VARCHAR(100) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_tenant_oauth_configs_provider ON tenant_oauth_configs(tenant_id, provider);

-- 4. Accounts Table (User integrations mapped to a tenant)
CREATE TABLE IF NOT EXISTS accounts (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID REFERENCES tenants(id) ON DELETE SET NULL,
    user_id UUID NOT NULL, -- Internal user reference inside the tenant
    provider VARCHAR(50) NOT NULL, -- 'google', 'outlook', 'caldav', 'ical'
    email VARCHAR(255) NOT NULL,
    status VARCHAR(50) NOT NULL DEFAULT 'active', -- 'active', 'invalid_credentials', 'suspended'
    encrypted_credentials BYTEA NOT NULL, -- Envelope-encrypted refresh/access tokens
    kms_key_version VARCHAR(100) NOT NULL, -- Key version identifier in Secret Manager
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_accounts_email_provider ON accounts(email, provider);
CREATE INDEX IF NOT EXISTS idx_accounts_tenant ON accounts(tenant_id);
CREATE INDEX IF NOT EXISTS idx_accounts_user_id ON accounts(user_id);

-- 5. Calendars Table
CREATE TABLE IF NOT EXISTS calendars (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    provider_calendar_id VARCHAR(255) NOT NULL,
    name VARCHAR(255) NOT NULL,
    description TEXT,
    timezone VARCHAR(100) NOT NULL DEFAULT 'UTC',
    is_primary BOOLEAN NOT NULL DEFAULT FALSE,
    is_read_only BOOLEAN NOT NULL DEFAULT FALSE,
    sync_token VARCHAR(500), -- google syncToken, outlook deltaToken, caldav sync-token
    webhook_channel_id VARCHAR(255),
    webhook_resource_id VARCHAR(255),
    webhook_expires_at TIMESTAMP WITH TIME ZONE,
    last_synced_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_calendars_provider_id ON calendars(account_id, provider_calendar_id);
CREATE INDEX IF NOT EXISTS idx_calendars_webhook ON calendars(webhook_channel_id) WHERE webhook_channel_id IS NOT NULL;

-- 6. Events Table (Unified calendar events)
CREATE TABLE IF NOT EXISTS events (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    calendar_id UUID NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
    provider_event_id VARCHAR(255) NOT NULL,
    title VARCHAR(255),
    description TEXT,
    location TEXT,
    start_time TIMESTAMP WITH TIME ZONE NOT NULL, -- Standardized to UTC
    end_time TIMESTAMP WITH TIME ZONE NOT NULL,   -- Standardized to UTC
    timezone VARCHAR(100) NOT NULL DEFAULT 'UTC', -- Original timezone of the event
    status VARCHAR(50) NOT NULL DEFAULT 'confirmed', -- 'confirmed', 'tentative', 'cancelled'
    transparency VARCHAR(50) NOT NULL DEFAULT 'opaque', -- 'opaque' (busy) or 'transparent' (free)
    recurrence_rule TEXT, -- RFC 5545 RRULE string
    recurring_event_id VARCHAR(255), -- Self-reference ID of master event if this is an exception
    etag VARCHAR(255), -- Concurrency version tag from provider
    version_id INT NOT NULL DEFAULT 1, -- Optimistic concurrency control counter
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_events_provider_id ON events(calendar_id, provider_event_id);
CREATE INDEX IF NOT EXISTS idx_events_time_range ON events(calendar_id, start_time, end_time) WHERE status != 'cancelled';
CREATE INDEX IF NOT EXISTS idx_events_recurring ON events(calendar_id, recurring_event_id) WHERE recurring_event_id IS NOT NULL;

-- 7. Attendees Table
CREATE TABLE IF NOT EXISTS attendees (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    email VARCHAR(255) NOT NULL,
    name VARCHAR(255),
    response_status VARCHAR(50) NOT NULL DEFAULT 'needsAction', -- 'accepted', 'declined', 'tentative', 'needsAction'
    is_organizer BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_attendees_event_id ON attendees(event_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_attendees_event_email ON attendees(event_id, email);

-- 8. Sync Logs Table (Used for debugging and Admin/SLO dashboards)
CREATE TABLE IF NOT EXISTS sync_logs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    calendar_id UUID NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
    sync_type VARCHAR(50) NOT NULL, -- 'webhook', 'full_sync', 'polling_fallback'
    status VARCHAR(50) NOT NULL, -- 'success', 'failed'
    duration_ms INT NOT NULL,
    events_synced INT NOT NULL DEFAULT 0,
    error_message TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_sync_logs_calendar ON sync_logs(calendar_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_sync_logs_status_time ON sync_logs(status, created_at DESC);

-- 9. Tenant-level and granular rate limit policies
CREATE TABLE IF NOT EXISTS tenant_rate_limits (
    tenant_id UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    requests_per_minute INT NOT NULL DEFAULT 600,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS project_rate_limits (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    project_id VARCHAR(128) NOT NULL,
    requests_per_minute INT NOT NULL,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, project_id)
);
CREATE INDEX IF NOT EXISTS idx_project_rate_limits_tenant_project ON project_rate_limits(tenant_id, project_id);

CREATE TABLE IF NOT EXISTS user_rate_limits (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    project_id VARCHAR(128) NOT NULL,
    user_id VARCHAR(255),
    email VARCHAR(255),
    requests_per_minute INT NOT NULL,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    CHECK (user_id IS NOT NULL OR email IS NOT NULL)
);
CREATE INDEX IF NOT EXISTS idx_user_rate_limits_user ON user_rate_limits(tenant_id, project_id, user_id);
CREATE INDEX IF NOT EXISTS idx_user_rate_limits_email ON user_rate_limits(tenant_id, project_id, email);
