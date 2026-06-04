CREATE TABLE IF NOT EXISTS rbac (
    id         SERIAL PRIMARY KEY,
    user_email TEXT        NOT NULL,
    tenant_id  TEXT        NOT NULL,
    role       TEXT        NOT NULL DEFAULT 'user',
    permissions TEXT[]     NOT NULL DEFAULT '{}',
    last_activity TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_email, tenant_id)
);
