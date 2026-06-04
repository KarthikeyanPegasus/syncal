# Architecture Specification: Distributed Calendar Sync & Scheduling Platform

This document describes the technical architecture, infrastructure topology, database schema, and reliability patterns for the Distributed Calendar Sync & Scheduling Platform. It is designed to be highly scalable, resilient, and to strictly honor provider rate limits.

---

## 1. System Topology on GCP

The platform utilizes a microservices architecture implemented in **Go** and deployed on **Google Cloud Platform (GCP)**. It decouples high-volume webhook ingress from background synchronization tasks using an asynchronous, event-driven pattern.

```
                                 +-------------------------+
                                 |   Calendar Providers    |
                                 |  (Google, MS, iCloud)   |
                                 +-------------------------+
                                    |                   ^
                     Webhooks       |                   |  API Calls (Delta Sync / Writes)
                     (HTTPS POST)   v                   |
               +-------------------------------------------+
               |              GCP Load Balancer            |
               +-------------------------------------------+
                 /                                       \
  Public Traffic/                                         \ Internal Dashboard
                v                                          v
+-------------------------------+          +-------------------------------+
|     Webhook Ingress Service   |          |      Dashboard API Service    |
|    (Go - Cloud Run / GKE)     |          |    (Go - Cloud Run / GKE)     |
+-------------------------------+          +-------------------------------+
                |
        Publish |
                v
+-------------------------------+
|     Cloud Pub/Sub (Buffer)    |
+-------------------------------+
                |
        Consume |
                v
+-------------------------------+
|     Pub/Sub Signal Consumer   |
|     (Go - Cloud Run / GKE)     |
+-------------------------------+
                |
    Signal /    |
  Start Wflow   v
+-------------------------------+          +-------------------------------+
|    Cadence Frontend Service   |          |       React Admin & SLA       |
|    (Orchestration Cluster)    |          |       Dashboard (macOS HIG)   |
+-------------------------------+          +-------------------------------+
        | History / Matching
        v
+-------------------------------+
|    Go Cadence Sync Workers    |
|    (GKE Pods - Worker Pool)   |
+-------------------------------+
  |            |            |           |                   |
  | SQL        | Lock/Limit | Secret    | Persist State     | Log / Metric
  v            v            v           v                   v
+--------+  +--------+  +--------+  +---------------+  +------------------+
| App DB |  | Memorystore| Secret |  |  Cadence DB   |  | Cloud Operations |
| Cloud  |  | for Redis  | Manager|  | (Cloud SQL    |  | (Monitoring/Trace|
| SQL PG |  |  (Redlock) | (KMS)  |  |  MySQL)       |  +------------------+
+--------+  +--------+  +--------+  +---------------+
```

### Infrastructure Components & GCP Mapping

1.  **GCP Load Balancer (GLB):** Handles external SSL termination and routes requests to appropriate backend services.
2.  **Webhook Ingress Service (Go):** A lightweight, stateless Go service optimized for maximum throughput. It accepts push notifications from providers, performs HMAC signature verification, publishes the notification payload to Cloud Pub/Sub, and immediately responds with `200 OK`.
3.  **Cloud Pub/Sub (Buffer Queue):** Absorbs high-throughput webhook spikes during peak calendar usage times, protecting the orchestration layer from database write concurrency shocks.
4.  **Pub/Sub Signal Consumer (Go):** A dedicated consumer service that reads webhook notification messages from Pub/Sub and signals the corresponding Cadence calendar sync workflow using `SignalWorkflow`.
5.  **Cadence Orchestration Cluster:** A set of GKE services (Frontend, History, Matching) that manage workflow states, task dispatch matching, and durable execution history.
6.  **Go Cadence Workers:** Background runners hosted on GKE that poll Cadence task lists and execute workflows and activities (e.g. executing synchronization loops, webhook renewals, and polling loops).
7.  **Cadence DB (Cloud SQL MySQL):** A dedicated database instance on Cloud SQL using the MySQL engine to support Cadence's low-latency history storage and task list persistence requirements.
8.  **Cloud SQL (PostgreSQL - App DB):** Highly available relational store containing our primary database tables (accounts, tenants, api keys, calendars, events, attendees, sync logs).
9.  **Cloud Memorystore for Redis:** Provides:
    *   *Distributed Locks:* Redis-based locks (`Redlock`) to ensure only one sync job runs concurrently per mailbox.
    *   *Rate Limit Registry:* Sliding window counters to track API request rates per account and per project.
    *   *Availability Cache:* Caches busy slots for hot calendars to speed up scheduling availability queries.
10. **Secret Manager:** Secures API credentials (e.g., OAuth Client Secrets) and encrypts customer integration access/refresh tokens in the DB via envelope encryption keys.

---

## 2. Database Schema Design (PostgreSQL)

The platform requires a highly indexed, relational schema to ensure fast queries for availability engine scans and transactional integrity for token updates.

```sql
-- Enable UUID extension
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- 1. Tenants Table
CREATE TABLE tenants (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    name VARCHAR(255) NOT NULL,
    company_url VARCHAR(255),
    status VARCHAR(50) NOT NULL DEFAULT 'active', -- 'active', 'suspended'
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);

-- 2. Tenant API Keys Table
CREATE TABLE tenant_api_keys (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    key_prefix VARCHAR(12) NOT NULL, -- e.g. 'cs_live_' or 'cs_test_'
    hashed_key VARCHAR(64) NOT NULL UNIQUE, -- SHA-256 hash
    name VARCHAR(100) NOT NULL,
    scopes VARCHAR(100)[] NOT NULL DEFAULT '{"all"}',
    last_used_at TIMESTAMP WITH TIME ZONE,
    expires_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_tenant_api_keys_hash ON tenant_api_keys(hashed_key);

-- 3. Tenant OAuth Configurations (Custom Override Credentials)
CREATE TABLE tenant_oauth_configs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    provider VARCHAR(50) NOT NULL, -- 'google', 'outlook'
    client_id VARCHAR(255) NOT NULL,
    encrypted_client_secret BYTEA NOT NULL, -- Envelope encrypted
    kms_key_version VARCHAR(100) NOT NULL,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX idx_tenant_oauth_configs_provider ON tenant_oauth_configs(tenant_id, provider);

-- 4. Accounts Table (User integrations mapped to a tenant)
CREATE TABLE accounts (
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
CREATE UNIQUE INDEX idx_accounts_email_provider ON accounts(email, provider);
CREATE INDEX idx_accounts_tenant ON accounts(tenant_id);
CREATE INDEX idx_accounts_user_id ON accounts(user_id);

-- 5. Calendars Table
CREATE TABLE calendars (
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
CREATE UNIQUE INDEX idx_calendars_provider_id ON calendars(account_id, provider_calendar_id);
CREATE INDEX idx_calendars_webhook ON calendars(webhook_channel_id) WHERE webhook_channel_id IS NOT NULL;

-- 6. Events Table (Unified calendar events)
CREATE TABLE events (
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
CREATE UNIQUE INDEX idx_events_provider_id ON events(calendar_id, provider_event_id);
CREATE INDEX idx_events_time_range ON events(calendar_id, start_time, end_time) WHERE status != 'cancelled';
CREATE INDEX idx_events_recurring ON events(calendar_id, recurring_event_id) WHERE recurring_event_id IS NOT NULL;

-- 7. Attendees Table
CREATE TABLE attendees (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    email VARCHAR(255) NOT NULL,
    name VARCHAR(255),
    response_status VARCHAR(50) NOT NULL DEFAULT 'needsAction', -- 'accepted', 'declined', 'tentative', 'needsAction'
    is_organizer BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_attendees_event_id ON attendees(event_id);
CREATE UNIQUE INDEX idx_attendees_event_email ON attendees(event_id, email);

-- 8. Sync Logs Table (Used for debugging and Admin/SLO dashboards)
CREATE TABLE sync_logs (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    calendar_id UUID NOT NULL REFERENCES calendars(id) ON DELETE CASCADE,
    sync_type VARCHAR(50) NOT NULL, -- 'webhook', 'full_sync', 'polling_fallback'
    status VARCHAR(50) NOT NULL, -- 'success', 'failed'
    duration_ms INT NOT NULL,
    events_synced INT NOT NULL DEFAULT 0,
    error_message TEXT,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_sync_logs_calendar ON sync_logs(calendar_id, created_at DESC);
CREATE INDEX idx_sync_logs_status_time ON sync_logs(status, created_at DESC);
```

---

## 3. Concurrency, Queueing, & Rate Limiting

To sync millions of mailboxes reliably, we employ a defensive, asynchronous design.

### A. The Mailbox Synchronization Loop
When a sync event is triggered:
1.  **Distributed Lock Acquisition:** The worker attempts to acquire a lock in Redis for the calendar: `lock_key = "lock:calendar:" + calendar_id` (expiry = 5 minutes).
    - Cadence enforces execution serialization per calendar ID because each calendar runs within a single stateful `CalendarSyncWorkflow` instance. The Redis lock provides secondary defense. If locked, the activity returns an error, and Cadence retries based on the activity retry policy.
2.  **Token & Credential Resolution:** 
    - Retrieve the account and decrypted tokens from PostgreSQL, requesting decryption from Secret Manager using the KMS key version stored in the account row.
    - If the account has a `tenant_id`, check the `tenant_oauth_configs` table (or Redis cache) for custom Client ID & Client Secret overrides for the provider.
    - If custom credentials exist, instantiate the provider client using the tenant's Client ID & Client Secret to refresh tokens and execute API operations.
    - Otherwise, default to the system-wide platform Client ID & Client Secret.
3.  **Fetch Deltas:** The worker calls the calendar provider using the resolved credentials and the stored `sync_token` or `deltaLink`.
4.  **Database Upsert:** The worker maps events to the database and performs a bulk transactional upsert:
    ```sql
    INSERT INTO events (calendar_id, provider_event_id, title, start_time, end_time, status, etag, version_id)
    VALUES (...)
    ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
        title = EXCLUDED.title,
        start_time = EXCLUDED.start_time,
        end_time = EXCLUDED.end_time,
        status = EXCLUDED.status,
        etag = EXCLUDED.etag,
        version_id = events.version_id + 1,
        updated_at = NOW()
    WHERE EXCLUDED.etag != events.etag OR events.etag IS NULL;
    ```
5.  **Release Lock:** The lock is removed from Redis.

### B. Rate Limit Honoring (Token Bucket Algorithm)
Third-party providers restrict API requests strictly. We track API rates dynamically in Cloud Memorystore for Redis.
*   **Per-Account Rate Limiter:** A Redis sliding-window check is performed before calling the provider (e.g., maximum 4 calls/second for Outlook).
*   **Per-Project/App Rate Limiter:** Prevents violating tenant-wide thresholds (e.g., Microsoft Graph tenant limits).
*   **Throttling & Backoff Engine:**
    - If a provider returns `429 Too Many Requests` or `503 Service Unavailable`, the sync worker reads the `Retry-After` header.
    - The worker writes a block flag in Redis for that account: `throttle:account:{account_id}` (expiry = `Retry-After` seconds + random jitter to prevent thundering herd).
    - The active activity returns a custom transient error (e.g. `ErrProviderThrottled` containing the `Retry-After` duration). Cadence catches this error and backs off the activity execution for that specific duration.

---

## 4. Reliability & Resilience Patterns

*   **Cadence Activity Retries:** If an activity fails (due to network timeout, transient errors, etc.), Cadence automatically retries based on the workflow's retry policy. We configure:
    - Initial Interval: `1 second`
    - Backoff Coefficient: `2.0`
    - Maximum Interval: `30 seconds`
    - Maximum Attempts: `5` (for standard sync activities).
*   **Failed Workflow DLQ routing:** If a workflow fails after all activity retries, Cadence routes the workflow to a failed state. An interceptor workflow registers this failure, updates PostgreSQL `sync_logs` with the stack trace, and notifies the Admin DLQ.
*   **Safety Polling Workflow:** Instead of cron sweeps, each calendar is associated with a long-running Cadence workflow (`CalendarSyncWorkflow`). If no webhook is received within a 6-hour window, the workflow's internal timer fires, executing a safety-sync activity to fetch changes.
*   **Graceful Degradation:** If database write latency spikes, the Cadence Matching Service holds the activity tasks in its internal queues (throttling worker polling rate) rather than dropping them, providing backpressure buffer capacity.

---

## 5. Operations & Monitoring (SLO / SLA Dashboards)

Observability is handled via **Google Cloud Monitoring** (Stackdriver) metrics, exposing real-time indicators through dashboard APIs built in Go.

### SLO (Service Level Objectives - Internal Health)
Internal objectives target system efficiency and lag thresholds.

| Service Level Indicator (SLI) | Target Metric | Metric Source | Remediation Action |
| :--- | :--- | :--- | :--- |
| **Inbound Processing Latency** | 99% of webhooks processed in `< 15s` | Go Ingress Webhook to Cadence Workflow signal-to-activity latency | Auto-scale worker pool on GKE |
| **Database Transaction Latency** | 95% of reads/writes `< 50ms` | Cloud SQL PostgreSQL metric | Auto-tune DB instance or scale read replicas |
| **Token Refresh Success Rate** | `> 99.9%` success rate | Go OAuth client logs | Trigger alerts for credential revocation workflows |
| **Queue Depth backlog** | `< 10,000` backlog tasks | Cadence Pending Task List backlogs | Scale up GKE Go Worker replicas |

### SLA (Service Level Agreements - Customer Commitments)
External commitments target overall availability and synchronization freshness.

*   **Platform Availability (Uptime SLA):** Target `99.95%` monthly API uptime. Calculated as:
    $$\text{Availability} = 1 - \frac{\text{Failed Requests (5xx)}}{\text{Total Requests}}$$
*   **Data Sync Freshness (Sync Lag SLA):** Target: `95%` of event changes on the provider calendar must be synchronized to the platform database in under **1 minute**. 
    - Measured by comparing the provider event's `updated` time field with our database record's `created_at`/`updated_at` time.
*   **Provider Outage Tracking:** Isolates platform failure from third-party vendor downtime (e.g., if Google Calendar API goes down, it is removed from SLA penalty clauses).
*   **Incident MTTR (Mean Time to Resolution):** Operational SLA of `< 4 hours` for critical Sev-1 integration failures.

---

## 6. Dashboard Interface Architecture

The system administrative interface is constructed using a **React** application designed to mimic macOS desktop aesthetics, ensuring a premium, structured UI experience.

### macOS HIG Design Directives
To provide a native-feeling desktop experience in the browser:
1.  **Visual Structure (Sidebar Layout):** 
    - A fixed **Source List Sidebar** on the left (width 220px) featuring a translucent background (using CSS `backdrop-filter: blur(20px) saturate(180%)` and a light glass borders).
    - Clear group headings in the sidebar (e.g., "OPERATIONS", "MONITORS", "SYSTEM").
2.  **Typography Stack:** 
    - Explicitly sets the system font to `-apple-system, BlinkMacSystemFont, "Segoe UI", Roboto` to force the rendering of **SF Pro** on Mac systems.
    - Restricts type sizes: Primary labels at 13px, titles at 16–22px, minimal light font weights.
3.  **UI Elements (Native macOS Elements):**
    - Cards have sharp corners (round radius = 6px to 8px).
    - Uses subtle grey-tinted card backgrounds with thin borders (`1px solid rgba(0, 0, 0, 0.08)`).
    - Action buttons use clean, bordered outlines with native Apple tint colors (primary accent `#007AFF`).
    - Uses official Apple system status colors for statuses (Green `#34C759` for operational, Amber `#FF9500` for throttled/degraded, Red `#FF3B30` for failed).

### Dashboard Navigation Map
*   **Admin Console:**
    - Connected user accounts list.
    - OAuth configuration controller.
    - Envelope Encryption key rotation portal.
    - Dead-letter queue manager (search stack traces, trigger manual job re-runs).
*   **SLO Monitor:**
    - Live-updating charts showing p95/p99 webhook end-to-end processing delays.
    - Cadence backlog counters (pending tasks list).
    - Redis connection pool health and lock acquisition latencies.
*   **SLA Monitor:**
    - Platform uptime metric panel.
    - Providers' API error rates (helps detect Google/Microsoft outages).
    - Sync lag statistics histogram (showing the percentage of events synced under 30s, 1m, 5m, and >5m).

---

## 7. Core Authentication & Integration Endpoints

The API Gateway routes requests to support the two distinct end-user authorization patterns.

### A. Pattern A (Direct Redirect) Endpoints

*   **OAuth Authorization Request**
    - **Endpoint:** `GET /v1/oauth/authorize`
    - **Purpose:** Initiates the calendar connection flow.
    - **Query Parameters:**
      - `provider`: `google` | `outlook`
      - `tenant_id`: The client's unique UUID.
      - `tenant_user_id`: The user's identifier within the tenant's application.
      - `redirect_uri`: The URL where the user will be redirected after completing the authorization handshake.
    - **Processor Logic:** Resolves whether the tenant has a custom Client ID configured in `tenant_oauth_configs`. If yes, it builds the consent screen redirect URL using that Client ID. Otherwise, it uses the platform's default Client ID.

*   **OAuth Callback Ingestion**
    - **Endpoint:** `GET /v1/oauth/callback`
    - **Purpose:** Handles the callback redirect from Google or Microsoft.
    - **Query Parameters:**
      - `code`: The authorization code issued by the provider.
      - `state`: The AES-encrypted JSON string containing `tenant_id`, `tenant_user_id`, `nonce`, and `redirect_uri`.
    - **Processor Logic:** Decrypts the state token, fetches the tenant's corresponding OAuth secrets (or platform defaults), exchanges the `code` for token payloads over the network, stores the credentials securely, and redirects the browser back to the tenant's original callback `redirect_uri`.

### B. Pattern B (Token Ingestion) Endpoint

*   **Service-to-Service Token Import**
    - **Endpoint:** `POST /v1/accounts/import`
    - **Purpose:** Allows tenants who manage their own OAuth screens to directly ingest tokens.
    - **Headers:**
      - `X-API-Key`: The tenant's authenticated API Key.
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
    - **Processor Logic:** The gateway validates the tenant ID using the hashed API key, calls the provider's token verification API to test the tokens, encrypts the credentials, saves the account row, and publishes a bootstrap task to Cloud Pub/Sub to trigger the Cadence sync workflow.
