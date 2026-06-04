# CalSync — Cache-Layer Sync Strategy

This document covers the design decisions, data model, and implementation plan for the
event-cache layer introduced to improve scalability, reduce provider API consumption,
and surface conflicts transparently to tenants.

---

## 1. Core Problem

Directly calling provider APIs on every list/read request exhausts rate limits quickly,
especially under multi-tenant load. Providers also have different capabilities —
Google and MS Graph support webhooks; CalDAV and iCal require polling. A unified
cache layer abstracts both and decouples reads from live provider calls entirely.

---

## 2. Inbound / Outbound Sync Directions

There are **two distinct sync boundaries** — they operate independently.

### Boundary 1: Provider ↔ CalSync (always on)

CalSync **always** syncs with the end-user's provider (Google, Outlook, CalDAV, iCal)
in both directions. This is not configurable — it is the core function of CalSync.

```
End-user's Google / Outlook / CalDAV
         ↕  (always bidirectional)
       CalSync cache layer
```

### Boundary 2: CalSync ↔ Tenant (controlled by sync_direction)

`sync_direction` controls **only** the CalSync ↔ Tenant boundary:

| Value | CalSync → Tenant | Tenant → CalSync |
|---|---|---|
| `both` (default) | ✓ CalSync pushes webhooks to tenant | ✓ Tenant can write events |
| `inbound` | ✓ CalSync pushes webhooks to tenant | ✗ Tenant writes blocked |
| `outbound` | ✗ CalSync does not notify tenant | ✓ Tenant can write events |
| `none` | ✗ | ✗ |

**"Inbound"** = CalSync → Tenant (events flow into the tenant's system from CalSync).  
**"Outbound"** = Tenant → CalSync (events flow out of the tenant's system to CalSync).

### Calendar connection flow

After OAuth completes, **no calendar is auto-selected**. The OAuth callback returns
`account_id`, `entity_id`, `provider`, and `email` in the redirect — the tenant's UI
calls `GET /v1/accounts/:id/calendars/available` to show the calendar picker, then
calls `POST /v1/accounts/:id/calendars` for each calendar the user selects, specifying
`sync_direction` per calendar. The default is `"both"`. Sync workflows start only
after this explicit selection.

Provider sync (CalSync ↔ Provider) begins immediately once a calendar is connected,
regardless of direction setting.

---

## 3. Entity ID

`entity_id` is the tenant-defined opaque identifier for the end-user or entity on
whose behalf a calendar is connected. It replaces the previous `user_id` field.

Tenants choose what this value represents — a UUID, email address, username,
internal record ID, or any other string. CalSync treats it as an opaque label
and stores it verbatim. It flows through:

- `GET /v1/oauth/authorize?entity_id=...` — initiates OAuth
- OAuth callback redirect params — returned as `entity_id=...`
- `POST /v1/caldav/connect` — `{ entity_id: "..." }`
- `POST /v1/ical/connect` — `{ entity_id: "..." }`
- `POST /v1/accounts/import` — `{ entity_id: "..." }`
- All account API responses — `"entity_id": "..."`

> **Note:** The `user_id` field in internal Kafka messages
> (`OutboundEventMessage.UserID`) retains its name for backward
> compatibility with existing message consumers. It maps to `entity_id`
> in API-facing contexts.

---

## 4. Cache Layer

### 4.1 Design principle

All list/read operations for calendar events are served from the local store.
We never paginate the provider API to answer a read request.

The cache is kept fresh by:
- **Webhooks** (Google push notifications, MS Graph subscriptions) — preferred, near-realtime
- **Polling with incremental sync tokens** (CalDAV `sync-token`, iCal snapshot diff) — fallback for providers that don't support webhooks

Provider capability is stored as a flag on the provider connection:

```
provider_connection.supports_webhooks: bool
```

If `false`, a polling worker handles that connection.

### 4.2 Retention window

Events are retained if:

```
event.end_time >= (now - 3 months)   -- lower bound: past 3 months
event.end_time <= (now + 12 months)  -- upper bound: 12 months forward (configurable)
```

A daily cron job deletes events outside this window.

### 4.3 Sharding

Storage is partitioned by `tenant_id`. Each tenant's events live in their own
partition (PostgreSQL table partitioning or a dedicated schema), so a high-volume
tenant does not affect others. Cross-tenant queries (e.g. admin analytics) go
through a separate aggregation path, never through the hot partitions.

---

## 5. Rate Limit Budget Allocation

When configuring a provider connection, the system administrator specifies the
provider's rate limit (requests/minute or requests/day). The budget is split
across three tiers using **token buckets**:

### During initial sync (bootstrapped = false)

| Tier | Allocation | Purpose |
|---|---|---|
| Initial sync | 30% | Full backfill on first connect |
| Incremental sync | 20% | Webhook-triggered / poll-triggered delta syncs |
| User-triggered | 50% | Explicit refresh requests from tenant clients |

Unused budget from any tier **bleeds into the others** (token bucket overflow),
so idle initial-sync budget is not wasted.

### After initial sync (bootstrapped = true)

Initial sync tier is dissolved. Budget is shared dynamically between:
- Incremental sync
- User-triggered requests

The split is configurable and adjusts based on queue depth of each tier.

**Note for setup UI:** When an admin connects a provider, display the estimated
time-to-bootstrap given the current rate limit and event count. Make the 30/20/50
split visible and editable.

---

## 6. Canonical Event Schema

To avoid false positives from provider-appended metadata, we normalize every event
into a canonical form before hashing or comparing.

### Canonical fields (owned by CalSync)

```
title
description
location
start_time          (UTC)
end_time            (UTC)
timezone
status              (confirmed | tentative | cancelled)
recurrence_rule
attendees[].email
attendees[].role    (required | optional | organizer)
```

### Explicitly excluded (provider-managed, not hashed)

| Field | Provider |
|---|---|
| `etag`, `sequence`, `updated` | Google |
| `htmlLink`, `conferenceData` (auto-injected Meet) | Google |
| `@odata.etag`, `changeKey`, `webLink` | MS Graph |
| `onlineMeeting` (auto-injected Teams) | MS Graph |
| `DTSTAMP`, `LAST-MODIFIED` | CalDAV / iCal |
| `attendees[].responseStatus` | All (changes without user action) |

### Hash computation

```
canonical_hash = sha256(json_canonical_sort(canonical_fields))
```

Use canonical JSON (sorted keys, normalized whitespace) so the hash is stable
across serialization differences.

---

## 7. Per-Event Sync State

Each stored event carries sync tracking fields alongside its canonical data.

### State machine

```
                         ┌─────────────┐
              initial ──►│   synced    │◄──────────────────────┐
                         └──────┬──────┘                       │
                                │                              │
                  inbound/      │         outbound             │
                  outbound      │         pushed OK /          │
                  change        │         inbound accepted      │
                  detected      ▼                              │
                         ┌─────────────┐                       │
                         │   pending   │──── resolved ────────►┘
                         └──────┬──────┘
                                │
                   both sides   │
                   changed      │
                   independently│
                                ▼
                         ┌─────────────┐
                         │  conflict   │◄── inbound disabled +
                         └─────────────┘    provider changed event
```

### States

| State | Meaning |
|---|---|
| `synced` | Local copy matches provider; no action needed |
| `pending_outbound` | Tenant update received; not yet pushed to provider |
| `pending_inbound` | Provider change received; webhook sent to tenant; awaiting tenant ack |
| `conflict` | Both sides diverged independently; needs resolution |

### Stored hash fields

| Field | Meaning |
|---|---|
| `last_outbound_hash` | Canonical hash of what was last successfully pushed to provider |
| `last_inbound_hash` | Canonical hash of what was last accepted from provider |
| `provider_etag` | Provider's own change token (etag / SEQUENCE number) |

---

## 8. Inbound Flow (Provider → CalSync)

```
1. Webhook received (or poll detects change)
2. Check provider_etag — if unchanged: skip entirely
3. Normalize provider payload → canonical form
4. Compute canonical_hash
5. Compare with last_inbound_hash
   a. Same → provider only changed their metadata (etag, Meet link, etc.) → skip
   b. Different → genuine change
6. Update cache with new canonical data
7. Update last_inbound_hash + provider_etag
8. Emit webhook / Pub-Sub event to tenant
9. If inbound direction is disabled for this calendar:
   → mark event state = conflict
   → increment conflict counter on calendar record
10. Else: mark event state = pending_inbound (awaiting tenant ack)
```

---

## 9. Outbound Flow (Tenant → CalSync → Provider)

```
1. Tenant client sends update to CalSync
2. Normalize incoming payload → canonical form
3. Compute canonical_hash
4. Compare with last_outbound_hash
   a. Same → no-op: ack to tenant, skip provider call
   b. Different → change detected
5. Compare with last_inbound_hash
   a. last_inbound_hash differs from last_outbound_hash → provider changed since
      last push → conflict candidate
   b. Otherwise → safe to push
6. If safe: push to provider
   → on success: update last_outbound_hash, mark state = synced
   → on failure: mark state = pending_outbound, enqueue retry
7. If conflict: mark state = conflict, increment counter, surface to tenant
```

### Idempotency check detail

The key insight: when a tenant receives an inbound webhook from CalSync and echoes
back an update with the same data, the canonical hash matches `last_outbound_hash`
(step 4a) and we short-circuit without calling the provider. This prevents a
feedback loop and saves rate limit budget.

---

## 10. Conflict Detection Cases

| Case | Trigger | Resolution |
|---|---|---|
| Provider changed event, inbound disabled | Inbound arrives, direction = outbound-only | Mark conflict |
| Both sides changed independently | Outbound arrives, `last_inbound_hash ≠ last_outbound_hash` | Mark conflict |
| Tenant received inbound webhook but sent stale outbound | Outbound timeslot doesn't match inbound canonical | Mark conflict |

### Conflict resolution strategies (tenant-selectable)

- **Provider wins** — overwrite local with provider version and push nothing
- **Local wins** — push tenant's version to provider, overwrite provider
- **Last write wins** — compare `updated_at` timestamps, apply newer
- **Manual** — surface diff to tenant client, require explicit resolution

### Conflict visibility

Each connected calendar record exposes:

```
calendar.conflict_count: int
calendar.conflicts: []{event_id, conflict_type, provider_version, local_version}
```

---

## 11. Implementation Phases

### Phase 1 — Foundation

- [ ] Define canonical event struct in `internal/models/event.go`
- [ ] Per-provider normalization functions in `internal/providers/{google,msgraph,caldav}/normalize.go`
- [ ] `canonical_hash`, `last_outbound_hash`, `last_inbound_hash`, `provider_etag`, `sync_state` columns on events table
- [ ] Tenant-partitioned event storage (PostgreSQL table partitioning by `tenant_id`)
- [ ] Daily cron for retention cleanup (`end_time < now - 3 months`)

### Phase 2 — Inbound pipeline

- [ ] Webhook ingress handler (Google, MS Graph) — verify signature, enqueue to Pub-Sub
- [ ] Poll worker for CalDAV / iCal with sync-token cursor tracking
- [ ] Inbound processor: etag check → normalize → hash compare → cache update → tenant webhook
- [ ] `bootstrapped` flag on provider connection; initial sync worker with 30% rate limit tier

### Phase 3 — Outbound pipeline

- [ ] Outbound endpoint for tenant updates
- [ ] Normalize → hash → idempotency check → provider push
- [ ] Retry queue for failed outbound pushes (`pending_outbound` state)
- [ ] Conflict detection on outbound (hash divergence check)

### Phase 4 — Rate limit token buckets

- [ ] Three-tier token bucket per provider connection (Redis)
- [ ] Budget bleed (overflow) between tiers
- [ ] Post-bootstrap tier collapse to dynamic split
- [ ] Setup UI: display estimated bootstrap time, editable tier split

### Phase 5 — Conflict UX

- [ ] `conflict_count` and conflict list on calendar record
- [ ] Conflict resolution API endpoint (accept strategy: provider_wins | local_wins | last_write_wins | manual)
- [ ] Conflict diff view in dashboard

### Phase 6 — Observability

- [ ] Per-tenant metrics: events synced, conflicts created/resolved, rate limit utilization
- [ ] Alert on conflict_count spike
- [ ] Sync lag tracking (time between provider change and cache update)

---

## 12. Key Invariants

1. **Reads never hit the provider API** — always served from cache.
2. **Canonical hash is computed over owned fields only** — provider metadata never affects it.
3. **`last_outbound_hash` is the idempotency key** — identical tenant round-trips are no-ops.
4. **Conflicts are never silently resolved** — always surfaced and tenant-acknowledged.
5. **Rate limit budget is enforced before any provider call** — no tier bypasses the token bucket.
