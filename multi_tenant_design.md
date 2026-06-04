# Design Specification: Multi-Tenancy & Custom OAuth Credentials

This document describes the design, database schema additions, authentication workflows, and admin interface components required to support a secure, multi-tenant scheduling infrastructure with Bring-Your-Own (BYO) OAuth credentials.

---

## 1. Domain & Architecture Concepts

In a multi-tenant calendar infrastructure, we distinguish between:
*   **The Platform:** Our core service, running the sync engine and exposing booking API endpoints.
*   **Tenants (Clients):** B2B customers who integrate our service into their software products.
*   **End Users:** The tenant's customers (e.g., consultants, doctors, sales agents) who connect their calendars.

### Security Isolation
*   **Data Partitioning:** All event data, calendars, and credentials are keyed by a unique `tenant_id`. No tenant can query or modify another tenant's resources.
*   **API Authentication:** Tenants authenticate their system-to-system requests to our API using custom **API Keys**.
*   **Consolidated Redirect URL Routing:** During authorization, we use a single centralized redirect URI. The tenant's identity is passed inside the encrypted OAuth `state` parameter to dynamically resolve client secrets and callbacks.

---

## 2. Database Schema Extensions

We add the following SQL tables to handle tenant management, api keys, and OAuth client credentials.

```sql
-- 1. Tenants Table
CREATE TABLE tenants (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name VARCHAR(255) NOT NULL,
    company_url VARCHAR(255),
    status VARCHAR(50) NOT NULL DEFAULT 'active', -- 'active', 'suspended'
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

-- 2. Tenant API Keys Table (Stripe-like security structure)
CREATE TABLE tenant_api_keys (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    key_prefix VARCHAR(12) NOT NULL, -- e.g., 'cs_live_' or 'cs_test_'
    hashed_key VARCHAR(64) NOT NULL UNIQUE, -- SHA-256 hash of plaintext key
    name VARCHAR(100) NOT NULL, -- e.g., 'Production API Key'
    scopes VARCHAR(100)[] NOT NULL DEFAULT '{"all"}', -- Fine-grained scopes
    last_used_at TIMESTAMP WITH TIME ZONE,
    expires_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_tenant_api_keys_hash ON tenant_api_keys(hashed_key);

-- 3. Tenant OAuth Configurations (Custom Credential Overrides)
CREATE TABLE tenant_oauth_configs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    provider VARCHAR(50) NOT NULL, -- 'google', 'outlook'
    client_id VARCHAR(255) NOT NULL,
    encrypted_client_secret BYTEA NOT NULL, -- Envelope-encrypted secret
    kms_key_version VARCHAR(100) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX idx_tenant_oauth_configs_provider ON tenant_oauth_configs(tenant_id, provider);

-- Altering existing accounts table to support Multi-Tenancy
ALTER TABLE accounts ADD COLUMN tenant_id UUID REFERENCES tenants(id) ON DELETE SET NULL;
CREATE INDEX idx_accounts_tenant ON accounts(tenant_id);
```

---

## 3. API Key Generation & Verification Flow

To authenticate tenants, we utilize a secure, low-latency API Key mechanism.

### A. API Key Format
API keys are generated using a human-readable prefix, a key identifier, and a cryptographically secure random token:
`cs_live_` + `[8 Character Key ID]` + `.` + `[32 Character Cryptographic Token]`
Example: `cs_live_a1b2c3d4.zXyWvUtSrQpOnMlKjIhGfEdCba987654`

### B. Security Rules for Storage & Validation
*   We **never** store the plaintext API Key token in our database.
*   Upon creation, we present the plaintext key to the Tenant administrator **once**.
*   We compute the **SHA-256 hash** of the token and store it in `hashed_key` alongside the prefix and name.
*   **Verification (Go Middleware):**
    ```go
    func APIKeyAuthMiddleware(db *sql.DB, redisClient *redis.Client) gin.HandlerFunc {
        return func(c *gin.Context) {
            apiKey := c.GetHeader("X-API-Key")
            if apiKey == "" {
                c.AbortWithStatusJSON(401, gin.H{"error": "API Key is missing"})
                return
            }

            // Extract prefix and token
            parts := strings.Split(apiKey, ".")
            if len(parts) != 2 {
                c.AbortWithStatusJSON(401, gin.H{"error": "Invalid API Key format"})
                return
            }

            // Hash the token portion
            hashed := sha256.Sum256([]byte(parts[1]))
            hexHash := hex.EncodeToString(hashed[:])

            // Perform Redis lookup (Cache aside)
            tenantID, err := getTenantIDFromCache(redisClient, hexHash)
            if err != nil {
                // Cache miss: query PostgreSQL
                var tID string
                err = db.QueryRow("SELECT tenant_id FROM tenant_api_keys WHERE hashed_key = $1", hexHash).Scan(&tID)
                if err != nil {
                    c.AbortWithStatusJSON(401, gin.H{"error": "Invalid API Key"})
                    return
                }
                tenantID = tID
                setTenantIDInCache(redisClient, hexHash, tenantID)
            }

            // Inject tenant ID context
            c.Set("tenant_id", tenantID)
            c.Next()
        }
    }
    ```

---

## 4. Dynamic OAuth Client Resolution Pipeline

When end users of a tenant authorize their calendars, we must dynamically select the OAuth configuration.

```mermaid
sequenceDiagram
    participant App as Tenant's Web Application
    participant Core as syncal Gateway (Go)
    participant Db as PostgreSQL / Redis Cache
    participant Provider as Google / Microsoft

    App->>Core: Request OAuth URL (includes X-API-Key, User ID)
    Core->>Db: Look up Tenant OAuth Config for provider
    alt Custom Config Exists
        Core-->>App: Return custom OAuth link (Tenant Client ID)
    else Fallback Default
        Core-->>App: Return default OAuth link (Platform Client ID)
    end
    App->>Provider: Redirect User to OAuth consent screen
    Provider->>Core: OAuth Code Callback (with encrypted state)
    Core->>Db: Decrypt state to get Tenant ID
    Core->>Db: Load matching OAuth Config (Client ID & Secret)
    Core->>Provider: Call Token Exchange API (using tenant Client ID & Secret)
    Provider-->>Core: Access & Refresh Tokens
    Core->>Db: Encrypt and save Tokens to Accounts table
    Core-->>App: Redirect back to Tenant App Callback
```

### OAuth State Parameter Structure
During initiation, we generate a state parameter containing:
1.  `tenant_id` (representing the client context).
2.  `nonce` (preventing CSRF).
3.  `redirect_uri` (the tenant's original callback URL).
We encrypt this JSON state using AES-GCM prior to redirecting the user to Google or Microsoft. 
When the provider performs the redirect callback, we decrypt the state parameter, extract the `tenant_id`, pull the client secret, complete the code exchange, and redirect the user back to the tenant's app.

---

## 5. End-User Authorization Patterns & Token Flow

To connect an end-user's calendar, the platform supports two integration patterns:

### Pattern A: Centralized Direct Redirect (Recommended)
This is the default, secure workflow where the end-user's OAuth tokens are generated, processed, and stored directly by the `syncal` gateway. The tenant's system never handles the user's plaintext tokens.

```
End-User              Tenant Application             syncal Gateway             Calendar Provider
   |                           |                            |                            |
   |-- 1. Click "Connect Calendar" ->                       |                            |
   |   (Initiates integration) |                            |                            |
   |                           |-- 2. Redirect to /oauth/authorize (with API Key) ------>|
   |                           |                            |                            |
   |<-- 3. Redirect user to Google/Microsoft consent screen -----------------------------|
   |                           |                            |                            |
   |-- 4. Authorize application permissions -------------------------------------------->|
   |                           |                            |                            |
   |<-- 5. Redirect code back to callback URL -------------------------------------------|
   |                           |                            |                            |
   |                           |                            |-- 6. Perform Token Exchange|
   |                           |                            |   (Get Access/Refresh keys)|
   |                           |                            |-- 7. Encrypt & Save tokens |
   |                           |                            |-- 8. Run initial bootstrap |
   |<-- 9. Redirect back to Tenant landing URL (with status verification code) -----------|
```

*   **Endpoint Detail (Authorization Init):**
    - The tenant's frontend redirects the user to:
      `GET https://api.syncal.io/v1/oauth/authorize?provider=google&tenant_user_id={unique_id_in_tenant_app}&tenant_id={tenant_id}&redirect_uri={tenant_callback_url}`
*   **Security Advantages:**
    - The tenant's backend and database are shielded from handling raw access/refresh tokens.
    - Simplified security compliance as token storage resides entirely in `syncal`.

### Pattern B: Service-to-Service Ingestion API (Custom Handshake)
This flow allows tenants who already have completed OAuth connections (e.g. migrating from their own system, or hosting their own OAuth screens) to import raw tokens over the API.

*   **API Ingestion Endpoint:**
    - **Endpoint:** `POST https://api.syncal.io/v1/accounts/import`
    - **Headers:**
      - `X-API-Key`: `cs_live_...`
      - `Content-Type`: `application/json`
    - **Request Payload:**
      ```json
      {
        "user_id": "tenant-user-uuid-12345",
        "provider": "google",
        "email": "user@domain.com",
        "credentials": {
          "access_token": "ya29.a0AfB_...",
          "refresh_token": "1//04...",
          "expires_at": "2026-05-26T12:00:00Z"
        }
      }
      ```
    - **Processing Rules:**
      1. *Token Validation:* Before accepting, the syncal gateway makes a lightweight validation request to Google/Microsoft to verify that the credentials are active.
      2. *Secure Storage:* If valid, the gateway encrypts the keys, saves the row to the `accounts` table, and triggers the sync loop.

---

## 6. Admin Dashboard Interfaces (React + macOS HIG)

The multi-tenant management view is integrated into our React UI, adhering strictly to the Apple macOS HIG style guidelines.

### UI Screens

1.  **Tenants Directory:**
    - Standard macOS-style search bar at the top (`Border: 1px solid rgba(0, 0, 0, 0.1)`, rounded, search icon).
    - Data list table with clean spacing, alternating row shading, and double-click actions to drill down into a tenant's detail page.
2.  **API Key Management Panel:**
    - Displays active API keys with a truncated view of the prefix (e.g. `cs_live_a1b2...`).
    - *Generate New Key Modal:* Opens a clean glass-pane dialog. When clicked, it displays the full plaintext key once in a prominent card using a monospace font, complete with a "Copy Key" button, warning the admin that the key cannot be shown again.
3.  **Client OAuth Config Integrations Cards:**
    - Structured as a native macOS Preferences pane.
    - Features toggle switches to enable/disable Custom OAuth Credentials per provider (Google / Microsoft).
    - Client ID and Client Secret inputs. Secrets are obfuscated with dot overlays (`••••••••`) and include a visual "Eye" toggle button.
    - Active validation indicators: When a user enters credentials, the backend performs a test query to verify the OAuth parameters, rendering a green status indicator (`#34C759`) or an amber warning (`#FF9500`) if authorization fails.
