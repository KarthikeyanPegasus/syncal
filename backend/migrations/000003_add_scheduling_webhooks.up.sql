-- Availability rules: per account per weekday working hours
CREATE TABLE IF NOT EXISTS availability_rules (
    id            UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    account_id    UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    weekday       SMALLINT NOT NULL CHECK (weekday BETWEEN 0 AND 6), -- 0=Sun … 6=Sat
    start_minute  INT NOT NULL CHECK (start_minute >= 0 AND start_minute < 1440),
    end_minute    INT NOT NULL CHECK (end_minute > 0 AND end_minute <= 1440),
    timezone      VARCHAR(64) NOT NULL DEFAULT 'UTC',
    created_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_availability_rules_account ON availability_rules(account_id);

-- Scheduling links (public booking pages)
CREATE TABLE IF NOT EXISTS scheduling_links (
    id                    UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id             UUID REFERENCES tenants(id) ON DELETE CASCADE,
    account_id            UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    slug                  VARCHAR(64) UNIQUE NOT NULL,
    title                 VARCHAR(255) NOT NULL,
    description           TEXT,
    duration_minutes      INT NOT NULL DEFAULT 30,
    buffer_before_minutes INT NOT NULL DEFAULT 0,
    buffer_after_minutes  INT NOT NULL DEFAULT 0,
    min_notice_hours      INT NOT NULL DEFAULT 0,
    max_days_ahead        INT NOT NULL DEFAULT 30,
    timezone              VARCHAR(64) NOT NULL DEFAULT 'UTC',
    active                BOOLEAN NOT NULL DEFAULT TRUE,
    expires_at            TIMESTAMP WITH TIME ZONE,
    created_at            TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_scheduling_links_tenant ON scheduling_links(tenant_id);
CREATE INDEX IF NOT EXISTS idx_scheduling_links_slug   ON scheduling_links(slug) WHERE active = TRUE;

-- Bookings: confirmed slots from scheduling links
CREATE TABLE IF NOT EXISTS bookings (
    id                  UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    scheduling_link_id  UUID NOT NULL REFERENCES scheduling_links(id) ON DELETE CASCADE,
    invitee_name        VARCHAR(255) NOT NULL,
    invitee_email       VARCHAR(255) NOT NULL,
    start_time          TIMESTAMP WITH TIME ZONE NOT NULL,
    end_time            TIMESTAMP WITH TIME ZONE NOT NULL,
    timezone            VARCHAR(64) NOT NULL,
    provider_event_id   VARCHAR(512),
    status              VARCHAR(50) NOT NULL DEFAULT 'confirmed',
    notes               TEXT,
    created_at          TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_bookings_link  ON bookings(scheduling_link_id);
CREATE INDEX IF NOT EXISTS idx_bookings_email ON bookings(invitee_email);

-- Tenant push-notification webhooks (platform → tenant)
CREATE TABLE IF NOT EXISTS tenant_webhooks (
    id               UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id        UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    url              TEXT NOT NULL,
    signing_secret   VARCHAR(128) NOT NULL,
    event_types      TEXT[] NOT NULL DEFAULT ARRAY['event.created','event.updated','event.deleted'],
    active           BOOLEAN NOT NULL DEFAULT TRUE,
    failure_count    INT NOT NULL DEFAULT 0,
    last_delivery_at TIMESTAMP WITH TIME ZONE,
    created_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_tenant_webhooks_tenant ON tenant_webhooks(tenant_id) WHERE active = TRUE;

-- Short-lived element tokens (for embedding SynCal UI securely)
CREATE TABLE IF NOT EXISTS element_tokens (
    token       VARCHAR(128) PRIMARY KEY,
    tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    account_id  UUID REFERENCES accounts(id) ON DELETE SET NULL,
    permissions TEXT[] NOT NULL DEFAULT ARRAY['availability'],
    origin      VARCHAR(512),
    expires_at  TIMESTAMP WITH TIME ZONE NOT NULL,
    created_at  TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_element_tokens_expiry ON element_tokens(expires_at);
