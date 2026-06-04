-- 000002_add_webhook_subscriptions_dlq.up.sql

-- Add Outlook subscription ID mapping to calendars
-- Microsoft sends subscription_id (not our calendar UUID) in webhook notifications
ALTER TABLE calendars ADD COLUMN IF NOT EXISTS subscription_id VARCHAR(255);
CREATE UNIQUE INDEX IF NOT EXISTS idx_calendars_subscription_id ON calendars(subscription_id) WHERE subscription_id IS NOT NULL;

-- Add webhook channel token for Google HMAC verification
ALTER TABLE calendars ADD COLUMN IF NOT EXISTS webhook_channel_token VARCHAR(255);

-- Track access token expiry so we skip refresh when still valid
ALTER TABLE accounts ADD COLUMN IF NOT EXISTS token_expires_at TIMESTAMP WITH TIME ZONE;

-- Dead Letter Queue for failed sync operations
CREATE TABLE IF NOT EXISTS dead_letters (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    calendar_id UUID REFERENCES calendars(id) ON DELETE CASCADE,
    tenant_id UUID REFERENCES tenants(id) ON DELETE SET NULL,
    provider VARCHAR(50),
    error_message TEXT NOT NULL,
    payload JSONB,
    retry_count INT NOT NULL DEFAULT 0,
    status VARCHAR(50) NOT NULL DEFAULT 'pending', -- 'pending', 'retrying', 'resolved', 'discarded'
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_dead_letters_status ON dead_letters(status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_dead_letters_tenant ON dead_letters(tenant_id);
CREATE INDEX IF NOT EXISTS idx_dead_letters_calendar ON dead_letters(calendar_id);
