# Implementation Plan: Distributed Calendar Sync & Scheduling Platform

This document describes the phase-by-phase engineering roadmap, code repository structures, dashboard components, and verification plans to build the Distributed Calendar Sync & Scheduling Platform.

---

## 1. Code Repository Structures

We recommend a monorepo layout containing both the **Go** backend services and the **React** dashboard frontend.

### A. Go Backend Directory Layout
Adhering to standard Go project layouts:
```
syncal/
├── backend/
│   ├── cmd/
│   │   ├── api/            # API Gateway & Scheduling Engine Entrypoint
│   │   ├── ingress/        # Webhook Ingress Receiver Entrypoint
│   │   └── worker/         # Sync Worker Consumer Engine Entrypoint
│   ├── internal/
│   │   ├── auth/           # OAuth token handling & encryption logic
│   │   ├── db/             # PostgreSQL queries & migrations (pgx/sqlc)
│   │   ├── locks/          # Redis locking client (Redlock)
│   │   ├── models/         # Unified Event/Calendar schemas
│   │   ├── providers/      # Google, MS Graph, CalDAV API clients
│   │   ├── ratelimit/      # Redis token bucket rate limit implementation
│   │   └── scheduling/     # Availability & free-busy calculation logic
│   ├── pkg/
│   │   └── logging/        # Structured JSON logging (slog)
│   ├── go.mod
│   └── Dockerfile
```

### B. React Frontend Directory Layout
Standard React layout (Vite-based):
```
syncal/
├── frontend/
│   ├── public/
│   │   └── assets/         # App icons and fonts
│   ├── src/
│   │   ├── components/     # UI Elements (Sidebar, Header, Card, macOS UI blocks)
│   │   ├── hooks/          # Custom hooks (useMetrics, useAccounts)
│   │   ├── pages/
│   │   │   ├── AdminConsole.jsx
│   │   │   ├── SloMonitor.jsx
│   │   │   └── SlaMonitor.jsx
│   │   ├── styles/
│   │   │   ├── variables.css # macOS system colors & gradients
│   │   │   └── global.css    # Typography, glassmorphism resets
│   │   ├── App.jsx
│   │   └── main.jsx
│   ├── package.json
│   └── vite.config.js
```

---

## 2. Phase-by-Phase Roadmap

```mermaid
gantt
    title Calendar Sync Platform Implementation Phases
    dateFormat  YYYY-MM-DD
    section Backend
    Phase 1: DB & Cryptography       :active, p1, 2026-06-01, 10d
    Phase 2: Provider Clients & Sync :         p2, after p1, 14d
    Phase 3: Locks & Cadence Sync    :         p3, after p2, 7d
    Phase 4: Ingress & Signals       :         p4, after p3, 7d
    Phase 5: Scheduling Engine       :         p5, after p4, 10d
    section Frontend
    Phase 6: macOS HIG Dashboards    :         p6, after p4, 14d
    section DevOps
    Phase 7: GCP & Cadence Setup     :         p7, after p5, 7d
```

### Phase 1: Database Setup & Cryptography (10 Days)
*   **Database Migrations:** Run Go migrations (`golang-migrate`) to initialize the PostgreSQL schema, including multi-tenant tables (`tenants`, `tenant_api_keys`, `tenant_oauth_configs`) and foreign keys on `accounts`.
*   **Access Token Encryption:** Implement Go encryption library utilizing AES-256-GCM envelope encryption. 
    - The data encryption key (DEK) is wrapped by a key encrypting key (KEK) managed in GCP Secret Manager. Used for both end-user credentials and tenant OAuth client secrets.
*   **OAuth Callback Controller:** Implement state-secured `/oauth/callback` endpoints for Google and Outlook, supporting dynamic state parsing for multi-tenant callbacks.

### Phase 2: Provider Client SDKs & Sync Engine (14 Days)
*   **Provider Connectors:** Implement HTTP client wrappers for Google Calendar (using Google SDK), Microsoft Graph, and a WebDAV parser for CalDAV.
*   **Multi-Tenant Gateway Routing:**
    - Write Go HTTP middleware to authenticate incoming tenant requests via `X-API-Key` headers matching SHA-256 database hashes.
    - Implement a dynamic OAuth Client Resolver that pulls custom Client IDs and Secrets from `tenant_oauth_configs` based on request context, falling back to system defaults.
*   **Full Sync Bootstrap Worker:** Build Go routines to fetch all events page-by-page, save delta sync tokens, and persist normalized data in PostgreSQL.
*   **Token Refresh Loop:** Background worker checking access token expirations and requesting refreshes prior to API calls.

### Phase 3: Concurrency Locks & Cadence Integration (7 Days)
*   **Cadence Go SDK Integration:** Set up the Cadence client and worker configurations inside the Go backend. Define task lists, workflows, and activity structures.
*   **Activity Registry:** Implement the primary Activities (Token Refresh, Fetch Delta Events, Postgres Upsert).
*   **Workflow Definitions:** Define `CalendarSyncWorkflow` (which accepts webhook signals or runs periodic sleeps to trigger sync activities) and `WebhookRenewalWorkflow`.
*   **Redis Lock Manager:** Implement `Redlock` client in Go to act as a secondary safety check during parallel execution attempts.

### Phase 4: Webhook Ingress & Pub/Sub Buffer (7 Days)
*   **Webhook Ingress Handlers:** Write high-performance Go endpoints checking provider message signatures.
*   **Pub/Sub Ingestion:** Configure Ingress to publish webhook notification payloads to Cloud Pub/Sub topics and respond immediately with 200 OK.
*   **Pub/Sub Signal Consumer:** Write a Go consumer worker that reads messages from Pub/Sub and executes `CadenceClient.SignalWorkflow` using the calendar ID.

### Phase 5: Availability & Booking Engine (10 Days)
*   **RRULE Expander:** Implement an RFC 5545 parser in Go to generate active instances of recurring events in a given time window.
*   **Free-Busy Aggregator:** Combine working hours, busy events, buffers, and timezone constraints into a final array of available slots.
*   **Collective & Round-Robin Booking API:** Write endpoints to route bookings across multiple hosts.

### Phase 6: Admin, SLO & SLA Dashboards (14 Days)
*   **Admin Console (React):** Create management tools for:
    - *Tenant Operations:* Directory lists, tenant profile configuration.
    - *Security Keys:* API Key generation/revocation with plaintext copy boxes.
    - *BYO Credentials:* Custom OAuth Client ID and Secret configuration forms with secret toggle masks and status validation hooks.
    - *Integrations & DLQ:* Connected integrations lists and dead-letter queue inspector.
*   **SLO Dashboard:** Build latency metrics charts (p95/p99 webhook delays, DB lock times).
*   **SLA Dashboard:** Construct platform availability calculations, third-party provider downtime charts, and sync lag histograms.
*   **macOS HIG Styling implementation:** Write modular CSS classes implementing macOS glassmorphism effects, standard borders, grids, and Apple-system colors.

### Phase 7: GCP & Cadence Cluster Provisioning (7 Days)
*   **Containerization:** Write multi-stage Dockerfiles for Go backend services (Web API, Ingress, Pub/Sub Signal Consumer, and Cadence Worker) and a node-build Dockerfile for React.
*   **Terraform & Helm Setup:** Write Terraform scripts to spin up GKE, Cloud SQL for PostgreSQL (App Database), Cloud SQL for MySQL (Cadence Database), Memorystore for Redis, Cloud Pub/Sub topics, and Secret Manager. Run Helm charts to deploy the Cadence cluster on GKE, configured to point to the MySQL database.

---

## 3. Detailed Dashboard Component Specifications

The front-end React interface is built around three views styled using Apple Human Interface Guidelines:

```
+---------------------------------------------------------+
| [ ] syncal-dashboard                         ( _ ) [x] |
+---------------------------------------------------------+
| (Sidebar)    | (Main Area)                              |
|              |                                          |
| OPERATIONS   | [ SLA UPTIME: 99.98% ]  [ SYNC LAG: 18s] |
| - Admin      |                                          |
|              | +-- Webhook Latency (p99) -------------+ |
| MONITORS     | | 40s|                                 | |
| - SLO        | | 20s|  _/\_      _/\                  | |
| - SLA        | |  0s+---------------------------------| |
|              | |    10:00  10:05  10:10  10:15  10:20  | |
| SYSTEM       | +--------------------------------------+ |
| - Settings   |                                          |
+--------------+------------------------------------------+
```

### A. Admin Dashboard Components
*   **Tenant Operations Panel:** A master-detail list of all client tenants, company info, and status controls.
*   **API Key Management Console:** Panel to generate client API keys (showing the plaintext key value once during generation) and revoke active keys.
*   **Bring-Your-Own OAuth Settings Card:** Panel to configure custom Google Cloud and Microsoft Azure Client IDs and Secrets per tenant, with visibility toggles and active server check indicators.
*   **User Integration Grid:** List of all connected calendars per tenant, sync states, and manual force-sync override buttons.
*   **Dead Letter Queue (DLQ) Manager:** Interface listing failed messages, showing the underlying stack trace (e.g., `401 Unauthorized during sync`), and providing checkboxes to "Retry" or "Discard" selected jobs.
*   **Configuration Portal:** Global settings to manage platform default OAuth credentials and rotate KMS envelope encryption keys.

### B. SLO Dashboard Components (Internal Metrics)
*   **End-to-End Processing Delay Chart:** Timeseries chart tracking the latency from provider webhooks to database writes (p95 and p99 metrics).
*   **Cadence Task List Metric Indicator:** Real-time gauge showing pending task counts in Cadence Matching Service.
*   **Database Query Health Monitor:** Live transaction latency charts.
*   **Redis Lock Acquirements Grid:** Displays active Redlocks, average lock duration, and lock collision rates.

### C. SLA Dashboard Components (External Commitments)
*   **Platform Availability Gauge:** Displays the monthly uptime percentage (Target `99.95%`).
*   **Third-Party Outage Matrix:** Real-time dashboard showing the status of provider APIs (Google Calendar, Office 365 API, Apple iCloud) by tracking their success rates.
*   **Sync Lag Histogram:** Breaks down the percentage of changes synchronized to our system in: `<30 seconds`, `<1 minute`, `<5 minutes`, and `>5 minutes`.

---

## 4. Verification & Testing Plan

### A. Automated Integration Testing
To verify code correctness without spending provider quotas:
*   **Mock Provider Servers:** Build a lightweight mock API server in Go that mimics the Google Calendar API and Microsoft Graph responses, including correct headers and pagination limits.
*   **Webhook Simulation:** Write test scripts in Go that generate mock webhook payloads, sign them, send them to our ingress controller, and verify that the sync engine writes the corresponding events to the PostgreSQL database.

### B. Concurrency & Load Testing
*   **Thundering Herd Simulation:** Execute load tests using `k6` to send 10,000 concurrent webhooks for the same calendar ID within 5 seconds.
    - *Success criteria:* Verify that the Redis Distributed Lock prevents database transaction collisions, that no jobs fail, and that all events are written in order.
*   **Rate Limiter Validation:** Configure a mock provider with a rate limit of 10 requests per second. Run 100 concurrent sync jobs.
    - *Success criteria:* Verify that the Redis token bucket successfully throttles jobs, returns no 429s from the mock provider, and handles the backoff delays correctly.
