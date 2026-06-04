# SynCal — Comprehensive Architecture Review

> **Reviewer perspective:** Principal Software Architect · Staff SRE · Product Manager · Security Engineer  
> **Review date:** 2026-05-31  
> **Codebase snapshot:** backend (Go/Cadence), PostgreSQL (19 migrations), Redis, Kafka

---

## Table of Contents

1. [Executive Summary](#executive-summary)
2. [System Map (as-reviewed)](#system-map-as-reviewed)
3. [Functional Correctness](#functional-correctness)
4. [Calendar Provider Differences](#calendar-provider-differences)
5. [Synchronization Logic](#synchronization-logic)
6. [Recurrence Analysis](#recurrence-analysis)
7. [Timezone Analysis](#timezone-analysis)
8. [Conflict Resolution](#conflict-resolution)
9. [Webhook Reliability](#webhook-reliability)
10. [Rate Limiting](#rate-limiting)
11. [Scalability](#scalability)
12. [Security Review](#security-review)
13. [SRE Review](#sre-review)
14. [Data Model Review](#data-model-review)
15. [Edge Cases (100+)](#edge-cases)
16. [Gap Summary by Severity](#gap-summary-by-severity)

---

## Executive Summary

SynCal is a production-grade, multi-tenant calendar synchronization platform built on Go, Cadence (durable workflows), PostgreSQL, Redis, and Kafka. The core sync machinery — canonical hashing, tiered rate limiting, echo suppression, DLQ, Cadence-based retry — is solid. The following review identifies **12 critical gaps**, **21 high-risk gaps**, **18 medium-risk gaps**, and **14 nice-to-have improvements**. The most severe issues cluster around: a hard-coded master encryption key in source (`auth.MasterKeySeed`), missing EXDATE/RECURRENCE-ID support in the recurrence engine, no DST-aware floating-time handling, no webhook payload retry (best-effort fire-and-forget to tenants), and no circuit breaker on provider API calls.

---

## System Map (as-reviewed)

```
Tenant API / Frontend
        │ X-API-Key
        ▼
   API Service (Gin)
        │ Kafka publish
        ▼
Kafka (syncal-outbound-events)
        │ consumer
        ▼
Outbound Worker ──────────────────────────────────► Provider API (Google/Outlook/CalDAV)
                                                            │
Provider Webhooks ─► Ingress Service ─► Kafka/PubSub       │ delta
                          │                    │            ▼
                          │ 200 OK             └──► Consumer ─► Cadence Signal
                          │                                         │
                          ▼                                         ▼
                   PostgreSQL                            CalendarSyncWorkflow
                   Redis (rate limits,                      │ SyncCalendarMailboxActivity
                          API key cache,                    │ RegisterWebhookActivity
                          provider quota,                   │ RenewWebhookWatchActivity
                          ordering locks)                   │
                                                            ▼
                                                       PostgreSQL (upsert events,
                                                           sync_token, sync_state)
                                                            │
                                                            └──► tenant_webhooks dispatch
```

**Providers supported:**
| Provider | Inbound | Outbound | Webhooks | Token type |
|---|---|---|---|---|
| Google Calendar | ✓ | ✓ | ✓ (Watch, 7d) | OAuth2 refresh |
| Microsoft Outlook/Graph | ✓ | ✓ | ✓ (Subscription, 2d) | OAuth2 refresh |
| CalDAV | ✓ | partial | ✗ (6h poll) | Basic auth |
| iCal (.ics feed) | ✓ (read-only) | ✗ | ✗ (6h poll) | None |

---

## Functional Correctness

### What Is Handled
- Event creation, update, and deletion via the outbound Kafka pipeline
- Incremental sync via sync tokens (Google) and delta tokens (Outlook)
- Full sync on first connect or after token expiration (410/`ErrorInvalidDeltaToken`)
- RSVP/attendee sync in canonical hash (attendee list is hashed and compared)
- Free/Busy distinction via `transparency` field (`opaque`/`transparent`)
- Calendar bootstrapping flag to control rate-limit tier transitions
- Read-only calendar detection via `is_read_only` field

### Missing or Partially Handled

| Feature | Status | Gap |
|---|---|---|
| **Recurring event EXDATE** | ❌ Missing | Excluded dates are not stored; deleted occurrences will reappear on next full sync |
| **RECURRENCE-ID (exception instances)** | ❌ Missing | Modified single occurrences of a series are treated as independent events |
| **Series split** | ❌ Missing | No concept of splitting a series mid-stream |
| **Organizer change** | ❌ Missing | Organizer field is not tracked in the data model |
| **Calendar ownership transfer** | ❌ Missing | No workflow or API endpoint handles calendar ownership migration |
| **Calendar sharing / ACL changes** | ❌ Missing | `is_read_only` is set at connect time; ACL changes mid-session are not re-evaluated |
| **Resource booking** | ❌ Missing | Conference rooms / resources are not modeled or synced |
| **RSVP response propagation outbound** | ⚠️ Partial | Inbound RSVP status is excluded from canonical hash deliberately; outbound attendee RSVP update is not a supported operation |
| **Availability changes without event change** | ⚠️ Partial | `transparency` is hashed but a provider-side free/busy toggle that doesn't change ETag may be missed |
| **Calendar deletion** | ⚠️ Partial | No `DELETE /calendars/:id` cleanup workflow that stops webhook watch, drains Kafka, tears down Cadence workflow |
| **Historical sync** | ⚠️ Partial | Initial sync is capped at `now → now+2yr`; past events are never fetched |
| **Backfill sync** | ❌ Missing | No API or workflow to trigger a historical backfill |

---

## Calendar Provider Differences

### Google Calendar

**Implemented correctly:**
- `events.list` with `syncToken` for incremental sync
- `singleEvents=false` during sync (preserves RRULE on master event)
- 410 Gone → full resync
- Watch channel registration and renewal (stop + re-watch pattern)
- HMAC channel token stored in `webhook_channel_token`

**Gaps:**
1. `singleEvents=true` is used in `ListEventsTimeRange` (availability queries) but `singleEvents=false` in `ListEvents` (sync). If a tenant queries availability on a calendar that has not been bootstrapped, they get inconsistent expansion. **(Medium)**
2. Google sends the **full RRULE array** (`["RRULE:...", "EXDATE:..."]`) in `event.Recurrence`. The code only stores `item.Recurrence[0]`, silently dropping `EXDATE:` and `RDATE:` entries. **(Critical)**
3. Google may return `recurringEventId` on an occurrence event during incremental sync. The `recurring_event_id` column exists in the schema but is **never populated** during the upsert in `activities.go`. **(High)**
4. `GoogleWatchTTL` is hard-coded to 7 days, but `WebhookRenewalWorkflow` sleeps for exactly 5 days. If the renewal activity fails all 3 retries (~6 minutes of backoff), the window between sleep end and watch expiry is only ~2 days. A slow renewal can miss a ~48h gap without safety polling. **(High)**
5. Google's push notification does not include **which event changed** — only that the calendar changed. The system correctly triggers a full incremental sync on every notification, which is correct. However, there is no deduplication within the 6-hour window if multiple notifications arrive for the same calendar simultaneously (creates N concurrent SyncCalendarMailboxActivity calls). **(Medium)**
6. **User-project rate limit** (`userRateLimitExceeded`) returns 403, not 429. The code re-tries 403 at the HTTP client level (`NewHTTPClientWithRetryStatuses(30s, http.StatusForbidden)`), but the Cadence activity does not surface this distinctly — the activity error string check for `[429]` in `isProviderRateLimited` will miss 403 rate-limit errors and write them to the DLQ instead of retrying. **(High)**

### Microsoft Outlook / Graph

**Implemented correctly:**
- Delta query with `@odata.deltaLink` for incremental sync
- `ErrorInvalidDeltaToken` → full resync
- Subscription creation with client-state verification
- Renewal via PATCH `/subscriptions/:id`
- Localhost guard before subscription creation

**Gaps:**
1. Outlook subscriptions expire in **4320 minutes (~3 days)**, but the code sets `expiresAt = now + 2 days` and the `WebhookRenewalWorkflow` sleeps 5 days. For Outlook, the 5-day sleep always overshoots the 2-day expiry window by 3 days. There is no Outlook-specific renewal cadence. **(Critical)**
2. Outlook delta tokens are stored as the full `@odata.deltaLink` URL (which can be hundreds of characters). The `sync_token` column is `VARCHAR(500)`. Long delta URLs can silently truncate, causing every subsequent sync to perform a full resync. Migration `000017` changed it to `TEXT`, but the migration check is sequential — any older deployment is at risk. **(High)**
3. `OutlookEvent.BodyPreview` (150 chars max) is mapped to `description`. Full event body is never fetched. Description-heavy events lose content, and the canonical hash reflects only the preview — hash will never match a full-body Google event if bidirectional sync is attempted. **(High)**
4. Outlook `calendarView` (used for availability) is correct. But `events/delta` does **not support `startDateTime`/`endDateTime`** as range filters the same way `calendarView` does — the delta endpoint ignores them when a deltaLink is present. On initial sync the `startDateTime`/`endDateTime` are appended to the initial delta URL, which is partially supported, but Microsoft's documentation notes that time-bound deltas are not guaranteed. **(Medium)**
5. Graph API throttles with `Retry-After` in seconds as a number, but the code reads `resp.Header.Get("Retry-After")` only for logging. The actual backoff is Cadence's exponential backoff (2s → 32s), which may be far shorter than the `Retry-After` value during heavy throttling. **(Medium)**
6. Outlook tenant-specific OAuth (single-tenant AAD apps) requires the `tenantID` in the token endpoint URL. The code always uses `"common"`. This will fail for tenants with **Conditional Access** policies that require single-tenant flows. **(Medium)**

### CalDAV

**Implemented correctly:**
- `sync-collection` REPORT for incremental sync
- `PROPFIND` for calendar discovery
- ETag-based conditional GET
- Basic auth with encrypted password

**Gaps:**
1. CalDAV `REPORT` with an empty sync-token triggers a full sync (correct), but a 403/404 response is interpreted as "token expired" and returns an error. Some CalDAV servers (Fastmail, Baikal) return **412 Precondition Failed** for expired tokens. The code will misclassify 412 as a generic API error and write it to the DLQ instead of triggering a full resync. **(High)**
2. `hrefToUID()` strips the `.ics` extension to derive the UID. If the server-assigned href does not match the `VCALENDAR:UID` field (legal per RFC 4791), the system will create duplicate events. **(High)**
3. No **PUT** (create/update) or **DELETE** for CalDAV outbound. The outbound worker has no `caldav` case for create/update/delete operations — calDAV accounts are silently treated as inbound-only even when `sync_direction = "both"`. **(Critical)**
4. CalDAV **Basic Auth** credentials are stored as the encrypted "refresh token" but there is no token refresh path. If the app-specific password changes, the account goes to `invalid_credentials` with no recovery flow. **(Medium)**
5. No `VTIMEZONE` parsing — CalDAV events with TZID references to non-UTC timezones will have their start/end times parsed incorrectly if the server does not inline `DTSTART;TZID=America/New_York`. **(High)**

### iCal (.ics feed)

1. iCal is inherently **read-only** (no outbound). No gap from a sync standpoint, but this is undocumented in the API.
2. iCal feeds don't have server-side push. The system uses the 6-hour Cadence safety timer, but missing events that appear and disappear within a 6-hour window are never captured. **(Medium)**
3. The ETag / Last-Modified for iCal is stored in `webhook_channel_id` / `webhook_resource_id` columns — semantically confusing and will cause confusion when reviewing database state. **(Low)**
4. Some iCal feeds (e.g., Google public calendar URLs) **redirect** via 302. The iCal HTTP client uses the default `http.Client` which follows redirects, but custom HTTP clients (`NewHTTPClient`) may not. **(Medium)**

### Exchange / EWS

- **Exchange on-premises / EWS is not supported at all.** Many enterprise customers use on-premises Exchange. No gap to fix but needs to be documented as out of scope. **(Nice-to-have)**

---

## Synchronization Logic

### Initial Sync
- Correctly bounded to `now → now+2yr` to avoid pulling full history.
- `bootstrapped` flag flips after first successful full sync, collapsing the initial-sync rate-limit tier.
- **Gap:** If the initial sync fails mid-pagination (partial pages written, no sync token saved), the next retry starts from scratch. This can create **duplicate events** if the same page is processed twice with differing ETag values. The UPSERT `ON CONFLICT` guards against true duplicates, but if the provider changes an event between retries (new ETag), the second pass will overwrite the first. **(Medium)**

### Incremental Sync
- Google `syncToken`, Outlook `deltaLink`, CalDAV `sync-token` all implemented.
- Echo suppression via `last_outbound_hash` correctly prevents tenant notification loops.
- **Gap:** When the sync token expires (410/`ErrorInvalidDeltaToken`), the code deletes all events for the calendar (`DELETE FROM events WHERE calendar_id = $1`) inside the transaction, then returns an error. The `tx.Commit()` is called before the return. This means: events are deleted, workflow error is returned, Cadence retries. On the next run, a new full sync begins. The delete-before-resync is a **data loss window** — any `pending_outbound` events that were not yet pushed to the provider will be permanently lost. **(Critical)**

### Webhook-Triggered vs Safety-Polling Sync
- `SyncType = "webhook"` or `"safety_polling"` correctly logged.
- 6-hour safety timer is a good fallback.
- **Gap:** No deduplication guard when multiple webhook signals arrive within the same Cadence workflow tick. The `selector.Select(ctx)` drains exactly one signal per iteration, so rapid-fire signals serialize correctly. However, if 10 webhooks arrive while the previous sync activity is running (activity takes up to 5 minutes), they queue in the Cadence signal channel. After the activity completes, the selector will trigger 10 more sync activities back-to-back. No coalescing occurs. **(Medium)**

### Full Resync
- Triggered manually via API or on token expiration.
- **Gap:** There is no **audit trail** of when a full resync was triggered and why. The `sync_logs` table only records `sync_type` as `"full_sync"` but not the trigger reason (token expiry, manual, etc.). **(Low)**

---

## Recurrence Analysis

### RRULE Support

The `ParseRRule` in `providers/rrule.go` handles: `FREQ`, `INTERVAL`, `COUNT`, `UNTIL`, `BYDAY`, `BYMONTHDAY`, `BYMONTH`, `WKST`.

**What's missing from RRULE parsing:**
| Field | Status | Impact |
|---|---|---|
| `BYHOUR` | ❌ Missing | Hourly recurring events expand incorrectly |
| `BYMINUTE` | ❌ Missing | Sub-hour recurrences silently ignored |
| `BYSECOND` | ❌ Missing | Rare but valid |
| `BYSETPOS` | ❌ Missing | "Last weekday of month" patterns fail |
| `BYWEEKNO` | ❌ Missing | ISO week-number recurrences fail |
| `BYYEARDAY` | ❌ Missing | Day-of-year recurrences fail |
| Negative `BYMONTHDAY` | ❌ Missing | `BYMONTHDAY=-1` (last day of month) is silently ignored |
| `EXDATE` | ❌ Missing | See below — most critical gap |
| `RDATE` | ❌ Missing | Additional occurrence dates never added |
| `RECURRENCE-ID` | ❌ Missing | Exception instances never linked to master |

### EXDATE — Critical Gap

Google stores excluded dates as a second entry in `event.Recurrence[]`, e.g.:
```
["RRULE:FREQ=WEEKLY;BYDAY=MO", "EXDATE;TZID=America/New_York:20260601T090000"]
```

The code does: `rrule = &item.Recurrence[0]` — only the first element is saved. The `EXDATE` is silently dropped. On the next full sync, deleted occurrences will reappear because the local DB has no record of the exception and the provider won't report them as cancelled events (they were never created as separate events).

**Impact:** Recurring events where individual occurrences were deleted will resurface after every full resync. **(Critical)**

### RECURRENCE-ID — High Gap

Google and Outlook both send exception instances (single-occurrence modifications) as separate events with a `recurringEventId`/`SeriesMasterID` pointing back to the master. The `recurring_event_id` column exists in the schema but is never populated in the upsert SQL in `activities.go`. Therefore:
- Modified occurrences appear as independent events with no series linkage
- If the master series is deleted, orphaned exceptions remain in the DB
- If a modified occurrence is deleted, the system re-creates it from the RRULE on the next sync

**Impact:** Broken series — exception tracking is non-functional. **(High)**

### Series Modifications

- Modifying "this and all following" (Google) creates a new master event and truncates the original RRULE. The system will handle this as two separate events (the truncated master and the new master) which is correct, but the relationship between them is lost. No series split concept exists.

### Recurrence Expansion (Availability Engine)

`rrule.go:Expand()` has a hard-coded `maxIterations = 1000`. For a daily recurring event over 3 years that's ~1,095 occurrences — marginally safe. For hourly events (if `BYHOUR` were supported) it would truncate to 1,000 hours (~41 days). The limit is also not surfaced to callers as an error; it silently drops remaining occurrences. **(Medium)**

---

## Timezone Analysis

### What's Handled
- Times are normalized to UTC in PostgreSQL (`TIMESTAMP WITH TIME ZONE`)
- Canonical hash normalizes to UTC before hashing
- Google event times parsed from `dateTime` (RFC3339, offset-aware) or `date` (all-day)
- Outlook times parsed from Graph's `"2006-01-02T15:04:05.0000000"` format (always UTC per Graph docs)
- iCal times converted to UTC via `ev.Start.UTC()`

### Critical Gaps

#### 1. Floating Times (All-Day Events)

Google sends all-day events as `date: "2026-06-01"` (no time, no zone). The code converts this to `"2026-06-01T00:00:00Z"` — midnight UTC. For a user in `America/New_York` (UTC-4), this stores the event starting at 8 PM the previous day local time. Cross-provider comparisons of all-day events will always show a timezone mismatch.

**Correct behavior:** All-day events should be stored with a flag (e.g., `is_all_day: bool`) and the date only, not a UTC timestamp. **(Critical)**

#### 2. DST Transitions

The `parseGoogleTime` function parses `"2006-01-02T15:04:05"` (no timezone offset) as UTC via Go's `time.Parse`. If Google returns a local datetime string (without offset, only timezone name), it will be misinterpreted as UTC.

Example: An event at `09:00 America/New_York` on a DST-transition day could be stored as `09:00 UTC` (4 hours off) if the dateTime string lacks the `+00:00` offset. This is rare but possible for recurring events where DTSTART has a TZID but the expansion uses local time. **(High)**

#### 3. User / Calendar Timezone Changes

If a user moves from one timezone to another and their calendar's default timezone changes, existing events with `timezone = "America/New_York"` are not re-evaluated. All-day events stored as UTC midnight will shift visually. There is no workflow to handle a timezone migration event. **(Medium)**

#### 4. Provider Timezone Differences

Google uses IANA timezone IDs (`America/New_York`). Outlook uses Windows timezone names (`Eastern Standard Time`). There is no translation layer. If an event created in Outlook with `TimeZone: "Eastern Standard Time"` is synced to Google, the timezone will be invalid for Google's API. **(High)**

#### 5. UNTIL in RRULE Without Timezone

`parseRRuleTime` in rrule.go parses `UNTIL` values in the formats `20060102T150405Z` and `20060102T150405`. RFC 5545 requires that `UNTIL` for events with DTSTART in UTC must be in UTC (`Z` suffix). For floating DTSTART, `UNTIL` is local time. The parser always converts to UTC, which is incorrect for floating DTSTART events. **(Medium)**

---

## Conflict Resolution

### Current Strategy

The system implements a **hash-based last-write-wins with conflict detection**:

1. Every event has `canonical_hash`, `last_inbound_hash`, `last_outbound_hash`
2. On inbound sync: if `canonical_hash != last_outbound_hash` AND `last_inbound_hash != last_outbound_hash` → conflict state
3. On outbound: if `last_inbound_hash != last_outbound_hash` → conflict, skip push
4. Echo suppression: if inbound hash matches `last_outbound_hash` → mark synced, no tenant notification

### Gaps

#### 1. Conflict Resolution Is Dead-End

Events in `sync_state = 'conflict'` are counted in `conflict_count` and exposed via the API, but there is no **automated resolution path**. Tenants receive the conflict count but no field-level diff, no resolution UI, and no way to choose "accept inbound" or "accept outbound" without writing custom code against the API. Conflicts accumulate indefinitely. **(High)**

#### 2. Race Condition: Inbound During Outbound Write

Scenario:
1. Tenant sends update → Kafka message enqueued
2. Provider pushes webhook for a concurrent provider-side change
3. Both inbound sync and outbound worker run concurrently
4. The inbound sync updates `canonical_hash` and `last_inbound_hash`
5. The outbound worker reads the old hash state (step 2 in `processOutboundJob`), sees no conflict, pushes the stale outbound
6. Result: outbound overwrites the newer provider change

The `loadOutboundHashState` reads from DB before acquiring the Redis lock. There is no re-check after the provider API call completes. **(High)**

#### 3. Version ID Skew

`version_id` is incremented on every inbound upsert but is never checked or incremented on outbound writes. The field is unused as an optimistic lock. A concurrent write from two different workers will silently overwrite without version conflict detection. **(Medium)**

#### 4. Echo Suppression False Positive

The echo suppression check: `WHEN EXCLUDED.canonical_hash = events.last_outbound_hash AND events.last_outbound_hash IS NOT NULL THEN 'synced'`. 

If two different content payloads happen to produce the same canonical hash (SHA-256 collision is astronomically unlikely but the edge case is: if a tenant sends update A, and an unrelated provider-side change B coincidentally produces the same canonical hash as A), the inbound change B will be classified as an echo of A and silently suppressed. The practical risk is negligible but worth noting for audit purposes. **(Low)**

---

## Webhook Reliability

### Inbound (Provider → SynCal)

**Handled correctly:**
- HMAC signature verification for Google (`X-Goog-Channel-Token`)
- `clientState` verification for Outlook
- Immediate 200 OK response before processing
- Cadence signal decoupled from HTTP response

**Gaps:**

1. **Lost webhooks — subscription gap:** Outlook subscriptions are created with `expiresAt = now+2d`. The `WebhookRenewalWorkflow` sleeps 5 days. This means Outlook subscriptions will always expire 3 days before renewal. During this 3-day window, the 6-hour safety timer is the only sync mechanism. **(Critical — see Provider section)**

2. **No webhook signature secret rotation:** `webhook_channel_token` for Google is a 16-byte hex string generated at registration time. There is no API endpoint to rotate it. If the token leaks (e.g., in logs), a bad actor can send fake Google webhook notifications. **(High)**

3. **Outlook webhook validation replay:** Outlook requires that the notification endpoint respond to a validation POST (with `validationToken` query param) during subscription creation. The ingress handler must support this. If it doesn't, subscription creation fails silently and falls back to polling. This validation endpoint behavior should be confirmed — it was not found in the reviewed ingress handler code. **(High)**

4. **Duplicate webhook delivery:** Both Google and Outlook may deliver the same notification multiple times (network retry). The signal sent to Cadence is idempotent (the workflow simply triggers another sync), so duplicates result in redundant sync cycles rather than data corruption. However, without a Redis dedup key, 10 duplicate webhooks = 10 sync activities = 10x provider API cost. **(Medium)**

5. **Out-of-order webhooks:** Webhooks arrive at the ingress out of order (network jitter, multiple Google data center sources). Since each webhook triggers a full incremental sync rather than processing the delta in the webhook payload, ordering is irrelevant — the sync always gets the latest state from the provider. This is correctly designed. ✓

### Outbound (SynCal → Tenant)

**Gaps:**

1. **Fire-and-forget delivery:** The `deliver()` function in `webhooks/dispatch.go` uses a `go deliver(...)` goroutine with no retry, no queue, no circuit breaker. If the tenant's endpoint is down, the notification is silently lost. There is a `failure_count` increment but no automatic redelivery or dead-letter for tenant webhook failures. **(High)**

2. **No tenant webhook retry queue:** Failed deliveries are counted in `failure_count` but never retried. A 5-second timeout on delivery means slow tenant endpoints silently drop notifications. **(High)**

3. **No tenant webhook circuit breaker:** If a tenant's endpoint has been failing for 100+ deliveries, SynCal continues attempting delivery on every sync cycle. No automatic deactivation after N consecutive failures. **(Medium)**

4. **Webhook body lacks event diff:** The `calendar.synced` event includes `entity_ids` (provider event IDs) but no field-level change data. Tenants must call the event fetch API for each changed event ID to get details. This creates N+1 API pressure on the tenant side and higher load on SynCal's read path. **(Medium)**

5. **No delivery ordering guarantee to tenant:** Tenant webhook deliveries run in separate goroutines per endpoint. If two consecutive sync events fire, the second may deliver before the first. Tenants receive unordered notifications. **(Low)**

---

## Rate Limiting

### Current Implementation

Tiered sliding-window rate limiting (Redis Lua script, millisecond precision) with:
- Global tenant+provider limit
- Per-tier soft limit (initial_sync 30%, incremental_sync 20%, user_triggered 50%)
- Per-account limit
- Per-user (email) limit

The Lua script is well-designed — no float64 precision loss, unique member keys, correct TTL refresh.

### Gaps

#### 1. Google 403 Not Classified as Rate-Limit

`isProviderRateLimited(err)` checks `strings.Contains(err.Error(), "[429]")`. Google returns **403 `userRateLimitExceeded`** for per-user quota exceeded and **403 `rateLimitExceeded`** for project quota. These 403s are retried at the HTTP client layer (`NewHTTPClientWithRetryStatuses(..., http.StatusForbidden)`) but after HTTP client retries are exhausted, the error surfaces as `[403]` in the activity error. `isProviderRateLimited` returns false, and the error is written to the DLQ. The correct behavior is to treat 403 quota errors as transient and let Cadence retry. **(High)**

#### 2. Retry Storm on Token Expiry

When the sync token expires (410), the code commits the `DELETE FROM events` transaction and returns an error. Cadence retries the activity. The retry sees `syncToken = NULL` (set by the prior run), so it triggers a full sync. If the full sync also fails (network issue), another retry begins. During a full sync, all events are re-fetched — potentially thousands of API calls. With 100 calendars all hitting 410 simultaneously (e.g., after a Redis flush), this creates a **thundering herd** against the provider. There is no jitter on full-sync retries. **(High)**

#### 3. Backpressure Missing on Kafka Consumer

The outbound worker reads Kafka messages and calls `ratelimit.CheckTieredProviderQuota`. On quota exhaustion, it returns an error that Cadence retries with backoff. However, the Kafka consumer keeps reading new messages while the Cadence workflow for the rate-limited calendar is retrying. This means Kafka consumer lag grows, and when the rate limit window resets, the system will attempt to process a large backlog simultaneously — creating a burst. **(Medium)**

#### 4. No Cross-Provider Quota Aggregation

If a tenant has both Google and Outlook calendars, the `globalKey` is scoped to `rl:pq:{provider}:{tenantID}`. A tenant who hits Google's quota can still consume Outlook quota at full speed. There is no cross-provider global tenant throughput cap. **(Medium)**

#### 5. Per-Day Rate Limit Not Enforced

The `provider_rate_limits` table has a `requests_per_day` column, but the tiered quota code only enforces per-minute limits. Daily limits are stored but never checked. **(Medium)**

#### 6. Rate Limit Cache Miss on Cold Start

`fetchProviderLimitsWithCache` caches limits in Redis. On cold start or after Redis flush, every concurrent activity hits PostgreSQL simultaneously to fetch limits. With 1,000 active calendars all syncing, this creates a stampede on the DB. There is no Redis warm-up on deployment. **(Medium)**

---

## Scalability

### At 1,000 Users

Current architecture handles this comfortably. One Cadence workflow per calendar, one Kafka partition per calendar (via hash key). PostgreSQL with proper indexes covers this tier.

**Estimate:** ~1,000 `CalendarSyncWorkflow` instances, ~1,000 `WebhookRenewalWorkflow` instances, ~2,000 Cadence workflow history entries. Redis holds O(1,000) sorted sets for rate limiting. Postgres has O(100K) events rows.

### At 10,000 Users

**Bottlenecks beginning to appear:**

1. **Cadence history growth:** With 100 iterations per `ContinueAsNew` cycle and 10,000 calendars, Cadence history DB (MySQL) sees ~1M workflow executions/day. The `maxIterations = 100` ContinueAsNew is appropriate but the Cadence history DB needs dedicated sizing. **(Medium)**

2. **Redis memory:** 10,000 sliding-window sorted sets × 600 entries each × ~100 bytes/entry = ~600MB just for rate-limit keys. Plus API key cache, provider quota cache. Memorystore must be sized for >2GB. **(Medium)**

3. **PostgreSQL sync_logs growth:** With 6-hour safety polling + webhook syncs, each calendar generates ~8 sync_log rows/day. 10,000 calendars × 8 rows × 365 days = ~29M rows/year. No partition, no TTL, no archival. The `idx_sync_logs_status_time` index will become expensive. **(High)**

4. **Webhook delivery goroutine leak:** With 10,000 calendars and frequent syncs, each sync fires `go deliver(...)` goroutines. If tenant endpoints are slow (5s timeout each), peak load could have 10,000+ concurrent goroutines waiting on HTTP responses. No goroutine pool or concurrency limit. **(High)**

### At 100,000 Users

1. **PostgreSQL events table:** ~100,000 users × ~500 events each = 50M rows. Without table partitioning by `calendar_id` or range-based sharding, sequential scans and VACUUM will degrade. **(Critical)**

2. **Kafka partition count:** Outbound messages are partitioned by `tenantID:provider:accountID:calendarID`. With 100K calendars, hash collisions become more frequent on a small partition count. Kafka topic needs explicit partition sizing (recommend ≥100 partitions). **(High)**

3. **Cadence task list:** All workflows and activities use `"syncal-task-list"`. A single task list is a bottleneck at high scale. Sharding by provider or tenant is needed. **(High)**

4. **Webhook ingress:** Google/Outlook send webhooks to a single endpoint. At 100K users, webhook storms during business hours could hit 10,000 webhooks/minute. The ingress must be horizontally scalable and stateless (it is). Kafka must absorb the burst. **(Medium)**

### At 1,000,000 Users

1. **Multi-region:** Single-region GCP deployment becomes a single point of failure. No cross-region replication strategy. **(Critical)**

2. **Database sharding:** PostgreSQL single-instance cannot handle 500M+ events rows without horizontal sharding (by tenant ID or consistent hash). **(Critical)**

3. **Cadence DB:** MySQL backing store for Cadence will be a severe bottleneck. Consider Cassandra backend or migration to Temporal with managed Cassandra. **(Critical)**

4. **Provider API costs:** At 1M users with 6-hour polling fallback: 1M × 4 polls/day × ~5 API calls/poll = 20M API calls/day to Google/Outlook alone. Google has a per-project quota of 1M requests/day across all users. Platform-level OAuth app quota will be exhausted. Tenant-owned OAuth apps (BYOK) become mandatory, not optional. **(Critical)**

5. **Kafka consumer lag:** Outbound events at 1M users with 100 updates/user/day = 100M Kafka messages/day (~1,200/second). Worker pool must scale proportionally. **(High)**

---

## Security Review

### Encryption

| Component | Status | Gap |
|---|---|---|
| Refresh tokens at rest | AES-256-GCM ✓ | Key is hard-coded in source (see below) |
| Client secrets at rest | AES-256-GCM ✓ | Same key issue |
| API keys | SHA-256 hash only ✓ | Correct — one-way hash |
| Transport (TLS) | GCP Load Balancer ✓ | |
| Tenant webhook payloads | HMAC-SHA-256 ✓ | |

#### CRITICAL: Hard-Coded Master Key

```go
// auth/resolver.go:20
var MasterKeySeed = []byte("syncal-production-32-byte-seed!!") // Exactly 32 bytes
```

This 32-byte seed is **committed to source code** and used to encrypt every refresh token and client secret in the database. Anyone with repository access can decrypt all stored credentials. This defeats the purpose of encryption at rest.

**Fix:** Load from GCP Secret Manager / environment variable. Never commit. Implement KMS envelope encryption: generate a Data Encryption Key (DEK) per record, encrypt DEK with KMS Key Encryption Key (KEK). **(Critical)**

#### High: No KMS Integration

`kms_key_version` is stored in `accounts` and `tenant_oauth_configs` but the `Decrypt` call always uses `auth.MasterKeySeed` regardless of `kms_key_version`. The KMS infrastructure is scaffolded but not wired. **(High)**

#### High: API Key Redis Cache Not Invalidated on Key Revocation

When an API key is deleted or expires, the Redis cache entry `apikey:{hashedKey}` persists for its 5-minute TTL. During this window, the revoked key continues to authenticate. **(High)**

**Fix:** On key deletion, explicitly `DEL apikey:{hashedKey}` from Redis.

#### High: OAuth State Parameter Not Expirable

`OAuthState` is encrypted and passed as the `state` parameter in OAuth flows. There is no expiry check on the state parameter. A stolen OAuth state URL can be replayed indefinitely (until the authorization server rejects it). **(High)**

**Fix:** Include a timestamp in the state payload and reject states older than 5 minutes.

#### Medium: Token Stored After Refresh Without Expiry Re-Check

```go
// activities.go:136
expiresAt := time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)
_, _ = a.DB.ExecContext(ctx, "UPDATE accounts SET token_expires_at = $1 WHERE id = $2", expiresAt, accountID)
```

`token_expires_at` is updated but never read to short-circuit token refresh. On every sync activity, `RefreshGoogleAccessToken` is called unconditionally, wasting an API call and a token refresh. **(Medium)**

#### Medium: Goroutine Credential Leak

In `SyncCalendarMailboxActivity`, `webhooks.CalendarSynced(...)` is called as `go webhooks.CalendarSynced(a.DB, tenantIDStr, ...)`. The goroutine closure captures `a.DB` and `tenantIDStr`. If the activity context is cancelled before the goroutine completes, the goroutine continues executing with the DB reference — potential for DB connection exhaustion or race on connection pool close. **(Medium)**

#### Medium: Webhook Signing Secret in Plaintext DB

`tenant_webhooks.signing_secret` is stored as `VARCHAR(128)` in plaintext. If the database is compromised, all tenant webhook signing secrets are exposed. **(Medium)**

#### Medium: RBAC Table Not Enforced

Migration `000019` creates an `rbac` table with `user_email`, `tenant_id`, `role`, `permissions`. However, no middleware or handler references this table. The RBAC schema exists but is a no-op. **(Medium)**

#### Low: Attendee Email Case Normalization Only Partial

In `canonical.go`, attendee emails are lowercased (`strings.ToLower`). In the attendees table insert, emails are stored as-is from the provider. A provider may return `JOHN@example.com` (Google sometimes does). Queries against the attendees table by email will miss case variants. **(Low)**

---

## SRE Review

### SLOs / SLIs

**Not defined.** No SLO document, no alerting policy, no error budget. This is a significant operational gap.

**Recommended SLOs:**

| SLI | Target SLO |
|---|---|
| Webhook-to-sync latency (P99) | < 30 seconds |
| Sync success rate (rolling 24h) | > 99.5% |
| Outbound event propagation latency (P99) | < 60 seconds |
| API availability | > 99.9% |
| Tenant webhook delivery success rate | > 99% |

### Monitoring Gaps

1. **No structured metrics emission.** `sync_logs` table is the only observability artifact. No Prometheus counters, histograms, or gauges. No latency distribution tracking. **(High)**
2. **No distributed tracing.** No trace ID propagated from API request → Kafka message → Cadence workflow → activity → provider call. Debugging a slow sync requires manual log correlation. **(High)**
3. **No alerting on DLQ growth.** The `dead_letters` table grows silently. No alert fires when `status = 'pending'` count exceeds a threshold. **(High)**
4. **No alerting on webhook expiry.** No alert fires when `webhook_expires_at < NOW() + 24h` AND the renewal workflow has not succeeded. **(High)**
5. **No alerting on conflict accumulation.** `conflict_count > 0` on a calendar never triggers a notification to the tenant or an internal alert. **(Medium)**
6. **No API error rate alerting.** The API service logs errors but no alert fires on elevated 5xx rates. **(High)**

### Runbooks

**Missing entirely.** Recommended runbooks:
- Sync token mass expiry recovery
- Webhook subscription lapse recovery
- Redis failure (rate limits, API key cache)
- Cadence worker crash recovery
- Dead letter queue replay
- Full tenant data export / deletion (GDPR)

### Disaster Recovery

1. **No database backup policy defined.** Cloud SQL automated backups should be configured with PITR (Point-In-Time Recovery) to 7 days. **(Critical)**
2. **No Redis persistence strategy.** Redis Memorystore with RDB or AOF snapshots is needed. Rate limit state loss is acceptable (self-healing), but API key cache loss means all requests hit PG until cache warms. **(Medium)**
3. **No Cadence DB backup plan.** The Cadence MySQL DB contains all in-flight workflow state. Loss means all active sync workflows must be restarted manually. **(High)**
4. **No cross-region failover.** Single-region GCP deployment. Any regional outage causes complete service unavailability. **(High)**
5. **No data export API for tenants.** GDPR Article 20 requires data portability. No endpoint to export all calendar/event data for a tenant. **(High)**
6. **No tenant deletion cascade workflow.** Deleting a tenant cascades in the DB but does not stop running Cadence workflows, cancel Kafka consumers for that tenant, or revoke provider webhook subscriptions. Orphaned Cadence workflows will continue running and failing. **(High)**

### Deployment / CI

1. Migration `000011` has a `down.sql` but most others do not. Rollbacks are not scripted. **(Medium)**
2. No Blue/Green or Canary deployment strategy documented. A bad migration with a schema change and an in-flight Cadence activity referencing old columns will panic the worker. **(Medium)**

---

## Data Model Review

### Event Schema

**Good:**
- `provider_event_id` + `calendar_id` unique index for upsert idempotency
- `sync_state` state machine (`synced`, `pending_inbound`, `pending_outbound`, `conflict`)
- `canonical_hash`, `last_inbound_hash`, `last_outbound_hash` for echo suppression
- `version_id` for optimistic concurrency (though not enforced)

**Gaps:**

| Field | Gap |
|---|---|
| `is_all_day` | Missing — all-day events stored as midnight UTC, losing semantic |
| `organizer_email` | Missing — organizer not tracked |
| `exdate` | Missing — excluded recurrence dates not stored |
| `recurrence_id` | Missing — exception override date not stored (only `recurring_event_id`) |
| `series_id` | Missing — no cross-calendar series linkage |
| `body_html` / `body_text` | Missing — only truncated `description` stored; Outlook bodyPreview is 150 chars |
| `conference_url` | Missing — video conferencing link not synced |
| `color` | Missing — Google/Outlook event colors not synced |
| `visibility` | Missing — public/private/confidential not stored |

### Attendees Table

- Attendees are stored per-event but **not synced incrementally**. On inbound sync, the upsert only updates the `events` row. Attendees are never deleted or updated via the sync path. A removed attendee from a Google event will persist in the `attendees` table indefinitely. **(High)**

### Calendar Schema

- `is_read_only` set at connect time, never refreshed. **(Medium)**
- `Bootstrapped` and `conflict_count` are good additions from migration 13.
- No `color` or `background_color` column for calendar metadata. **(Low)**

### Sync Token Storage

- `sync_token TEXT` (post-migration 17) is correct for Outlook delta URLs.
- CalDAV sync tokens can also be long URLs — correctly stored in same column.

### Future Migration Risks

1. **Adding `is_all_day` requires backfill:** All existing events with `start_time = midnight UTC` that were originally all-day events must be identified and flagged. No safe automatic heuristic exists. **(High)**
2. **Splitting `events.description` from `BodyPreview` to full body:** Requires a new column and an on-demand fetch from the provider — cannot be backfilled from stored data alone. **(Medium)**
3. **Attendee sync delta:** The current schema assumes full attendee replacement per sync, but the sync path never replaces attendees. Adding proper delta attendee sync requires a migration and an activity rewrite. **(High)**
4. **Sharding `events` by `tenant_id`:** Future horizontal scale requires this. Adding `tenant_id` to the `events` table (currently only accessible via `calendars → accounts → tenant_id`) will require a multi-table migration. Adding it now as a denormalized column is strongly recommended. **(High)**

---

## Edge Cases

> 100+ edge cases, categorized and with impact/detection/mitigation.

---

### Category A: Provider-Specific (30 cases)

| # | Scenario | Impact | Detection | Mitigation |
|---|---|---|---|---|
| A1 | Google returns `items: []` with `nextSyncToken` on an unchanged calendar | Zero events processed, sync_token updated correctly | Sync log: 0 events_synced | Already handled correctly ✓ |
| A2 | Google sync token expires mid-pagination (410 on page 3 of 5) | Pages 1-2 committed, then full DELETE on tx | 410 error in sync log | Re-check token before each page; partial data loss is possible |
| A3 | Google event with `status: "tentative"` — not classified as cancelled | Tentative events stored as 'confirmed' | Canonical hash mismatch | Map Google `status` to local `status` field |
| A4 | Google recurring master event deleted but instances remain in delta | Orphaned instances in local DB | Orphan detection query | When master is deleted, cascade-delete instances |
| A5 | Google workspace user transferred to different org — same email, new account ID | Duplicate account rows, diverging sync state | Alert on `idx_accounts_email_provider` violation | Email+provider unique index will throw constraint error; catch and merge |
| A6 | Google API returns duplicate events in same page (API bug) | UPSERT handles it, but `eventsSynced` overcounts | eventsSynced > actual page size | Deduplicate page items by ID before processing |
| A7 | Google Watch channel receives `X-Goog-Resource-State: sync` (initial handshake) | Triggers unnecessary full sync | `sync` resource state string | Filter `sync` state notifications at ingress |
| A8 | Google Watch channel receives notifications for a calendar that no longer exists in DB | Activity fails with calendar not found | DB query returns 0 rows | Gracefully return nil (stop the workflow) |
| A9 | Google Calendar deleted by user while sync is active | `listEvents` returns 404 | 404 in sync log | Mark calendar as deleted, stop workflow |
| A10 | Google returns event with `summary: null` (untitled event) | `title` stored as NULL | Check for NULL title in API responses | Handle NULL title gracefully (already done — `*string`) |
| A11 | Outlook delta token URL exceeds 500 chars (old VARCHAR limit) | Truncation → perpetual full resync | Sync token length metric | Migration 17 fixed this; verify all deployments applied it |
| A12 | Outlook subscription validation POST not handled by ingress | Subscription creation fails silently | Subscription ID NULL in DB | Implement validation endpoint handler |
| A13 | Outlook sends `@removed: {"reason": "changed"}` (soft delete / move) | Event deleted from DB but re-created in different calendar | Duplicate detection | Distinguish reason: "changed" means moved, not deleted |
| A14 | Outlook shared mailbox calendar sync | `users/{userID}` endpoint may not work for shared mailboxes | 403 errors in sync log | Use `/me` endpoint or shared mailbox-aware routing |
| A15 | Outlook event with `type: "occurrence"` in delta (expanded occurrence) | Stored as independent event, not linked to master | `type` field check | Use `seriesMasterId` to link occurrences |
| A16 | CalDAV server returns 412 on expired sync token | Misclassified as generic error, goes to DLQ | DLQ entries with 412 in message | Add 412 handling → full resync trigger |
| A17 | CalDAV href UID mismatch (href != VCALENDAR UID) | Duplicate events created | Duplicate detection query | Parse and use `VCALENDAR:UID` as primary key, not href |
| A18 | CalDAV VTIMEZONE component missing from response | Time parsing failure, event stored with wrong time | Invalid time in DB | Fetch full VCALENDAR with VTIMEZONE and parse |
| A19 | CalDAV basic auth fails (app password expired / changed) | All CalDAV syncs fail with 401 | Account status not updated | Catch 401 → set account to `invalid_credentials` |
| A20 | iCal feed returns 302 redirect to a different URL | HTTP client follows redirect (correct), but URL stored in `provider_calendar_id` is stale | Feed URL changes | Store final redirected URL after first successful fetch |
| A21 | iCal feed returns non-standard charset (ISO-8859-1) | Parser fails or produces garbage characters | Parse errors in sync log | Detect charset from Content-Type header and transcode |
| A22 | iCal feed with `DTSTART;VALUE=DATE` (all-day, no time) | Stored as midnight UTC, wrong for all-day events | All-day event time mismatch | Add `is_all_day` flag and store date-only |
| A23 | Provider returns event with start > end time | Invalid event stored, scheduling engine produces negative slot | start_time > end_time check | Validate and reject/flag on inbound |
| A24 | Provider returns event with zero-duration (start == end) | Invalid event in availability calculations | Detect zero-duration | Validate and flag as conflict |
| A25 | Google API quota completely exhausted at project level | All tenant syncs fail simultaneously | Mass 403 errors | Implement circuit breaker; force-enable BYOK OAuth mode |
| A26 | Outlook tenant has MFA / Conditional Access enabled | Token refresh fails with `interaction_required` | Auth error in logs | Detect and mark account as `requires_reauth` |
| A27 | iCal feed protected with HTTP Basic Auth | `NewICalClient` sends no auth headers | 401 on fetch | Support `username:password@url` encoding or per-feed auth config |
| A28 | Google sends `X-Goog-Channel-Expiration` header with wrong epoch | `expiresAt` computed as `now+7d` hardcoded, not from header | Header mismatch | Parse expiration from header for accuracy |
| A29 | Outlook subscription silently expired (Graph API bug) | No notifications delivered; 6h safety timer is fallback | Last webhook delivery gap > 6h | Alert on gap > 6h + active subscription renewal |
| A30 | Provider returns a new event that conflicts with an existing local `pending_outbound` event (same time slot, different provider ID) | Two events at the same time, different provider IDs | Overlap detection query | Detect time overlaps and surface as soft conflict |

---

### Category B: Recurrence Edge Cases (20 cases)

| # | Scenario | Impact | Detection | Mitigation |
|---|---|---|---|---|
| B1 | `EXDATE` dropped from Google's `recurrence[]` array | Deleted occurrences reappear after full resync | Diff between expected occurrences and actual | Parse all elements of `recurrence[]`, store EXDATE separately |
| B2 | `RECURRENCE-ID` exception instance — single occurrence modified | Orphaned exception, not linked to master | `recurring_event_id` is NULL when should be set | Populate `recurring_event_id` from `recurringEventId` |
| B3 | Series split: user edits "this and following" | Original series truncated; new series created; no linkage | Two series with no parent-child relationship | Store `parent_series_id` and `split_at_date` |
| B4 | `FREQ=HOURLY` recurrence | Not supported; silently expands as empty | No occurrences returned from `Expand` | Add HOURLY support or explicitly reject |
| B5 | `BYSETPOS=-1` (last occurrence in period) | Not supported; silently ignored | Expansion returns wrong occurrences | Add BYSETPOS support |
| B6 | `BYMONTHDAY=-1` (last day of month) | Not supported; value parsed as int `-1`, `advance()` produces wrong date | Availability shows incorrect occurrences | Handle negative BYMONTHDAY values |
| B7 | `UNTIL` with local time (no `Z`) for floating event | Parsed as UTC; UNTIL is 4h off for US Eastern events | Occurrences cut short or extended | Parse UNTIL as local time when DTSTART has TZID |
| B8 | `COUNT=0` in RRULE (no occurrences) | `r.Count = 0` branch allows all occurrences (count check disabled) | Infinite loop up to maxIterations | Treat COUNT=0 as error or no occurrences |
| B9 | `INTERVAL=0` in RRULE | `advance()` returns dtStart on every iteration; infinite loop | CPU spike | Validate INTERVAL >= 1 |
| B10 | `RRULE:FREQ=WEEKLY;BYDAY=MO,WE;INTERVAL=2` (biweekly on Mon and Wed) | `expandWeeklyByDay` uses `r.Interval` correctly, but weekly iteration starts from dtStart's Monday, not necessarily the WKST | Occurrences may be off by one week | Respect `WKST` in `expandWeeklyByDay` |
| B11 | Recurring event exception that is itself a recurring event | Not modeled; `recurring_event_id` is a single field | Data model cannot represent nested recurrences | Document as unsupported; provider rarely allows this |
| B12 | Master recurring event updated (RRULE changed) while exceptions exist | Exceptions become orphaned (their `recurringEventId` is still valid, but their date may no longer be in the new RRULE) | Exception dates outside new RRULE | Validate exceptions against new RRULE on master update |
| B13 | `RDATE` (additional occurrence dates) entirely ignored | Extra dates not in the RRULE are missed | Missing occurrence complaints | Parse and store RDATE list |
| B14 | All occurrences of a series deleted — master remains | Master event in DB with status 'confirmed' but no future occurrences | Stale master event | Delete master when all occurrences are EXDATE'd or COUNT=0 |
| B15 | DST transition during a recurring series | An occurrence on the day of DST transition (e.g., `FREQ=DAILY;DTSTART=09:00 EST`) should fire at 09:00 local, but will be stored as 14:00 UTC (EST) and 13:00 UTC (EDT) | Occurrence at wrong time on DST day | Store `timezone` per-occurrence and re-compute UTC on read |
| B16 | `FREQ=YEARLY` with `BYMONTH=2;BYMONTHDAY=29` (Feb 29) | On non-leap years, occurrence falls on Feb 28 or skipped depending on RFC interpretation | Leap year occurrence mismatch | Follow RFC 5545 §3.3.10 — skip non-existent dates |
| B17 | Recurrence rule with `BYDAY=5MO` (5th Monday of month) | `BYSETPOS` not supported; the "nth weekday" modifier in BYDAY is not parsed | Wrong occurrences | Parse `[+/-]n` prefix from BYDAY tokens |
| B18 | Master event in one provider, exception in another provider (cross-provider series) | Exceptions cannot be linked across providers | Cross-provider `recurring_event_id` lookup fails | Document as unsupported; detect and surface as conflict |
| B19 | Exception instance deleted — should revert to original occurrence | Deleting an exception (RECURRENCE-ID override) should restore the original RRULE expansion for that date | Exception deleted; original occurrence missing | Model exception deletion as EXDATE removal |
| B20 | `COUNT` vs `UNTIL` both present (invalid per RFC) | Behavior undefined; code evaluates both — whichever triggers first | Inconsistent occurrence count | Reject RRULE with both COUNT and UNTIL; treat COUNT as primary |

---

### Category C: Timezone Edge Cases (15 cases)

| # | Scenario | Impact | Detection | Mitigation |
|---|---|---|---|---|
| C1 | All-day event stored as midnight UTC | Shows wrong day in user's timezone | Date mismatch in UI | Add `is_all_day` flag; store date string separately |
| C2 | DST spring-forward: clock jumps from 02:00 to 03:00 | An event at 02:30 local doesn't exist; stored as 02:30 UTC which is wrong | Parsing error or silent wrong time | Validate parsed time exists in target timezone |
| C3 | DST fall-back: 01:30 occurs twice | Ambiguous time stored as one of two UTC times depending on parse order | Events show at wrong time after DST | Store with explicit offset, not just timezone name |
| C4 | Outlook Windows timezone name → IANA translation missing | `TimeZone: "Eastern Standard Time"` stored in `timezone` field; invalid for tz database lookups | Time parsing failures in scheduling engine | Embed Windows-to-IANA timezone map |
| C5 | User changes their profile timezone in Google | Google updates all future recurring event times; entire series is resent via incremental sync | Mass "change" notifications to tenant | Detect user-timezone-change events specifically |
| C6 | CalDAV DTSTART;TZID=America/New_York without VTIMEZONE component | Go's time package requires the timezone to be loaded from the system; server-only TZID references fail | Parse error; event stored at wrong time | Bundle IANA timezone database; parse VTIMEZONE if present |
| C7 | Event spans DST boundary (e.g., 1:00–3:30 AM on DST day) | Duration is not 2.5 hours; end_time in UTC correctly calculated but display will be confusing | No direct impact on storage | Document that duration calculation must use UTC diff |
| C8 | Floating time event (no timezone, not UTC) in iCal | `ParseICSEvent` returns `ev.Start` without timezone; stored as UTC | Events appear in wrong timezone | Require timezone on all events; apply calendar default timezone if missing |
| C9 | Calendar timezone changed (e.g., Google calendar moved from NYC to LA) | `calendar.timezone` column is not updated on incremental sync | Events show in wrong timezone | Re-fetch calendar metadata on each full sync |
| C10 | `UNTIL=20260310T020000Z` on a FREQ=DAILY event that spans DST | On DST day, the 02:00 UTC moment may not correspond to the expected local time | Occurrence count off by 1 | Compute UNTIL in the event's timezone |
| C11 | Tenant in `+05:30` timezone (India) — all-day event stored as midnight UTC is in previous day | All-day event of June 1 appears as May 31 23:30 UTC | Date off by one in IST region | Use date-only storage for all-day events |
| C12 | RRULE `UNTIL` value in local time (without `Z`) for non-UTC events | `parseRRuleTime` always converts to UTC; for local UNTIL, the series may end early | Missing occurrences near series end | Respect DTSTART timezone for local UNTIL values |
| C13 | Two events with identical UTC time but different timezone names | Canonical hash includes `Timezone` field; same event created in two timezones has different hashes | False conflict detected | Normalize timezone to UTC offset for hashing |
| C14 | Provider returns RFC2445 (old spec) timezone IDs not in IANA database | Timezone parsing fails silently; falls back to UTC | Event time off by hours | Maintain a legacy timezone alias map |
| C15 | Calendar with `timezone: ""` (empty string) in database | `time.LoadLocation("")` returns UTC in Go, which is correct but silently wrong for non-UTC calendars | Inconsistent timezone display | Enforce non-empty timezone at database level (CHECK constraint) |

---

### Category D: Webhook Edge Cases (15 cases)

| # | Scenario | Impact | Detection | Mitigation |
|---|---|---|---|---|
| D1 | Provider delivers webhook to expired subscription endpoint | Notifications stop; 6h polling is fallback | Last webhook delivery gap > 3h | Monitor last delivery timestamp; alert on gap |
| D2 | Webhook delivered twice (provider retry) | Two sync activities triggered concurrently | Duplicate Cadence signals queued | Coalesce duplicate signals in Cadence with dedup key |
| D3 | Webhook delivered out of order (notification for event B before event A) | Each notification triggers full incremental sync; final state is correct | No ordering issue with full sync approach | Already handled by full-sync approach ✓ |
| D4 | HMAC verification fails for valid webhook (clock skew in signature) | Webhook silently dropped; sync delayed to 6h | Increased 403/401 in ingress logs | Log HMAC failures with channel ID for investigation |
| D5 | Google sends `X-Goog-Resource-State: not_exists` for deleted calendar | Resource state not explicitly handled; treated as normal notification | Calendar deleted but sync continues | Handle `not_exists` state → stop workflow |
| D6 | Outlook sends lifecycle notification (subscription about to expire) | Graph sends `lifecycleNotificationUrl` reminder; no handler | Subscription expires unexpectedly | Handle lifecycle notifications → trigger immediate renewal |
| D7 | Tenant webhook endpoint returns 5xx | One delivery failure counted; no retry | `failure_count` grows; tenant misses events | Implement exponential retry queue for tenant webhooks |
| D8 | Tenant webhook endpoint is a redirect (302) | `http.Client` default follows redirects; new URL is not stored | Delivery succeeds but goes to unexpected host | Pin to original URL; do not follow redirects |
| D9 | Tenant webhook signing secret leaked / compromised | Attacker can spoof webhook events to tenant | No automatic detection | Provide secret rotation API endpoint |
| D10 | Tenant webhook URL unreachable (DNS failure) | Delivery fails; goroutine exits after 5s timeout | `failure_count` increments | Auto-disable after N consecutive failures; notify tenant |
| D11 | Tenant webhook receives duplicate events (two syncs for same change) | Tenant processes the same event twice | Idempotency key missing from payload | Add `delivery_id` (UUID) to every webhook payload |
| D12 | Google Watch channel registered but token not stored in DB | Webhook receives valid notifications but HMAC fails (no token to verify against) | 403 in ingress; sync falls to polling | Make token storage atomic with Watch registration |
| D13 | Outlook subscription for deleted calendar still active | Provider continues delivering notifications for non-existent calendar | Orphaned subscription in Microsoft Graph | Clean up subscription when calendar is deleted from DB |
| D14 | Webhook payload too large (many changed events) | `calendar.synced` payload with hundreds of `entity_ids` may exceed tenant's payload size limit | Delivery fails with 413 | Chunk large entity ID lists or summarize |
| D15 | Tenant webhook receives `event.inbound.pending_ack` but event already resolved | Tenant acknowledges stale event ID | Stale ACK attempt on already-synced event | Check current `sync_state` before processing ACK |

---

### Category E: User Actions (10 cases)

| # | Scenario | Impact | Detection | Mitigation |
|---|---|---|---|---|
| E1 | User revokes OAuth consent from provider's settings page | Refresh token invalidated; all syncs fail with `invalid_grant` | Auth errors; account stuck in active status | Detect `invalid_grant` → set account to `invalid_credentials` |
| E2 | User disconnects calendar then immediately reconnects | New account row created; duplicate webhook subscriptions | Duplicate `idx_accounts_email_provider` error | Upsert account; stop old webhook before starting new one |
| E3 | Tenant deletes account via API without stopping running workflows | Cadence workflow continues; activities fail with foreign key errors | FK violation in sync logs | Implement account deletion workflow: stop Cadence, revoke webhook, cascade |
| E4 | User has 300+ calendars (Google supports up to 250 per page) | `ListCalendars?maxResults=250` returns page 1 only; remaining calendars silently missed | Calendar count mismatch | Paginate `calendarList` endpoint |
| E5 | User rapidly creates/deletes events (stress test) | Outbound Kafka messages queue faster than worker processes | Kafka consumer lag grows | Queue depth metric + backpressure alert |
| E6 | Tenant updates event via API while inbound sync is processing same event | Race condition; inbound wins (ETag check in UPSERT) or outbound wins | `version_id` mismatch | Implement optimistic locking in outbound path |
| E7 | Tenant sends `DELETE` for non-existent event ID | `provider_event_id` lookup returns empty; error logged as permanent | DLQ entry for delete of ghost event | Return 404 in API immediately if event not in DB |
| E8 | User changes event timezone from New York to London | New canonical hash; detected as change; correctly synced | Hash change detected | Correctly handled by hash comparison ✓ |
| E9 | Tenant sends batch of 1,000 event creates simultaneously | 1,000 Kafka messages; 1,000 Cadence workflows started; provider rate limits hit immediately | 429 storm in outbound worker | Batch creates into a single provider batch API call |
| E10 | User books two overlapping appointments from two devices simultaneously | Both write to provider; provider accepts both; sync fetches both as valid | Overlap not detected by SynCal | Detect and flag overlapping `confirmed` opaque events |

---

### Category F: System Failures (15 cases)

| # | Scenario | Impact | Detection | Mitigation |
|---|---|---|---|---|
| F1 | Redis goes down | All rate-limit checks fail open (error path returns error, Cadence retries); API key cache misses; fall through to PG | Redis health check alert | Graceful degradation: allow requests on Redis error; rate limit from DB |
| F2 | PostgreSQL primary failover | All activities fail; Cadence retries pile up; if failover > 5min, MaxAttempts exhausted → DLQ | PG health check alert | Cloud SQL HA with <60s failover; Cadence retries cover brief gap |
| F3 | Cadence worker crashes mid-activity | Cadence reschedules the activity on another worker (within ScheduleToStartTimeout=10min) | Cadence task list lag metric | Already handled by Cadence ✓ |
| F4 | Kafka broker down during outbound publish | `PublishOutboundEvent` returns error; API returns 500 to tenant | Kafka health check | Client retry with backoff; consider synchronous fallback for critical ops |
| F5 | Cadence history DB (MySQL) is full | New workflow executions fail; `ContinueAsNew` fails | Cadence metrics: workflow task failures | Size Cadence MySQL appropriately; set TTL on completed workflows |
| F6 | Activity context deadline exceeded during pagination | Partial pages committed; next retry re-fetches from beginning (correct if UPSERT handles duplicates) | Activity timeout in Cadence | Ensure UPSERT idempotency for all paginated events ✓ |
| F7 | Outbound Kafka writer opens new connection per publish | `kafka.Writer` is created and closed inside `PublishOutboundEvent` on every call | Goroutine/connection leak at high throughput | Reuse a shared `kafka.Writer` (connection pooling) |
| F8 | Mass webhook renewal failure (Cadence worker down for 5 days) | All Google Watch channels expire; syncs fall to 6h polling for all calendars | Global sync latency spike | Alert on expiry approaching; recovery procedure to re-register all watches |
| F9 | Sync token saved in DB but provider has rolled it forward | Next sync uses stale token; provider returns 410 | 410 error triggers resync | 410 resync path correctly handles this ✓ |
| F10 | Dead letter table grows without bound | DB storage exhaustion; performance degradation | No DLQ size alert | Add TTL-based DLQ cleanup job; alert on DLQ size > threshold |
| F11 | Goroutine pool exhaustion from `go webhooks.CalendarSynced(...)` | With 10,000 concurrent syncs, 10,000 goroutines fire at once | High memory / goroutine count | Use bounded worker pool for webhook delivery goroutines |
| F12 | `tx.Rollback()` called after `tx.Commit()` (deferred) | `defer tx.Rollback()` is called after `tx.Commit()` — `sql.Tx.Rollback` on an already-committed transaction returns an error which is silently ignored | Not a runtime issue; Go's `sql` package handles this gracefully | Use explicit rollback-or-commit pattern without defer ✓ (already handled by Go) |
| F13 | Two Cadence workers pick up the same workflow task | Cadence's task matching prevents this at the protocol level | N/A | Already handled by Cadence ✓ |
| F14 | Redis sorted set for rate limiting becomes very large (no eviction) | Memory pressure; Lua script ZCARD becomes slow | Redis memory metric | Sliding window eviction in Lua is correct; add `EXPIRE` correctly (already done ✓) |
| F15 | Tenant API key created but Redis warm-up is cold; first request hits PG | Slightly slower first request; not a failure | P99 latency spike | Acceptable; cache populated on first hit ✓ |

---

## Gap Summary by Severity

### Critical (Fix Before Production)

| ID | Finding | Area |
|---|---|---|
| SEC-1 | Hard-coded `MasterKeySeed` in source code — all credentials decryptable by anyone with repo access | Security |
| SYNC-1 | EXDATE silently dropped from `recurrence[]` array — deleted occurrences reappear after resync | Recurrence |
| SYNC-2 | 410 resync deletes all events then returns error — Cadence retry causes data loss of `pending_outbound` events | Sync Logic |
| CALDAV-1 | CalDAV outbound (create/update/delete) not implemented despite `sync_direction = "both"` support | Provider |
| OUTLOOK-1 | Outlook subscription expires in 2d but `WebhookRenewalWorkflow` sleeps 5d — 3-day notification gap per calendar | Webhook |
| TZ-1 | All-day events stored as midnight UTC — wrong day for non-UTC users; no `is_all_day` flag | Timezone |
| SCALE-1 | No database backup / PITR configured — full data loss risk on DB failure | SRE/DR |

---

### High (Fix Before Scale)

| ID | Finding | Area |
|---|---|---|
| GOOGLE-1 | Google 403 `userRateLimitExceeded` not classified as rate-limit error → goes to DLQ instead of retrying | Rate Limit |
| GOOGLE-2 | `recurring_event_id` never populated in upsert SQL — exception instances orphaned | Recurrence |
| GOOGLE-3 | `GoogleWatchTTL=7d` but renewal sleeps 5d; renewal failures leave <2d gap before expiry | Webhook |
| OUTLOOK-2 | `BodyPreview` (150 chars) used for description — full event body lost; hash mismatch vs. Google | Provider |
| CALDAV-2 | 412 response not handled — expired CalDAV token goes to DLQ instead of triggering resync | Provider |
| CALDAV-3 | `hrefToUID()` may use wrong identifier — duplicate events if href ≠ UID | Provider |
| CALDAV-4 | No VTIMEZONE parsing — CalDAV events with TZID may parse at wrong time | Timezone |
| SEC-2 | KMS `kms_key_version` stored but never used — KMS not wired | Security |
| SEC-3 | Revoked API key still valid for 5-minute Redis TTL after deletion | Security |
| SEC-4 | OAuth state parameter has no expiry — replay attacks possible | Security |
| SEC-5 | Tenant webhook signing secrets stored in plaintext | Security |
| FUNC-1 | Attendees never updated/deleted via sync path — removed attendees persist indefinitely | Functional |
| FUNC-2 | Calendar deletion does not stop Cadence workflow or cancel webhook subscriptions | Functional |
| FUNC-3 | Tenant deletion does not stop orphaned Cadence workflows | SRE/DR |
| OPS-1 | No metrics/tracing — no Prometheus, no trace IDs | SRE |
| OPS-2 | No alerting on DLQ growth, webhook expiry, conflict accumulation | SRE |
| OPS-3 | No GDPR data export endpoint | SRE/DR |
| SCALE-2 | `sync_logs` table grows indefinitely — no partition, no TTL | Scalability |
| SCALE-3 | Webhook delivery goroutines unbounded — goroutine pool exhaustion at scale | Scalability |
| TZ-2 | Outlook Windows timezone names not translated to IANA — time parsing fails cross-provider | Timezone |
| CONFLICT-1 | Conflict state has no resolution path — conflicts accumulate without remedy | Functional |

---

### Medium (Address Before 10K Users)

| ID | Finding | Area |
|---|---|---|
| RRULE-1 | `BYSETPOS`, `BYWEEKNO`, `BYYEARDAY`, negative `BYMONTHDAY` not supported | Recurrence |
| RRULE-2 | `maxIterations=1000` in Expand() silently drops occurrences beyond limit | Recurrence |
| SEC-6 | Token refresh called on every sync — `token_expires_at` never read to skip unnecessary refresh | Security/Perf |
| SEC-7 | RBAC table exists but is never enforced by any middleware | Security |
| OPS-4 | No runbooks for: sync token mass expiry, Redis failure, Cadence crash, DLQ replay | SRE |
| OPS-5 | No SLO/SLI definitions or error budget | SRE |
| SCALE-4 | All Cadence workflows on single task list — bottleneck at 100K users | Scalability |
| SCALE-5 | `requests_per_day` limit stored but never enforced | Rate Limit |
| SCALE-6 | Kafka writer opens new TCP connection per `PublishOutboundEvent` call — pool exhaustion | Scalability |
| CONFLICT-2 | Race condition: inbound sync and outbound worker can both run concurrently on same event | Conflict |
| WEBHOOK-1 | No retry queue for failed tenant webhook deliveries | Webhook |
| WEBHOOK-2 | No circuit breaker on tenant webhook delivery — keeps hitting failed endpoints | Webhook |
| TZ-3 | RRULE `UNTIL` in local time always treated as UTC | Timezone |
| OUTLOOK-3 | Outlook `Retry-After` header value not respected — Cadence backoff may retry too fast | Rate Limit |
| OUTLOOK-4 | Single-tenant AAD apps not supported — Conditional Access policies fail | Provider |

---

### Nice-to-Have (Post-1.0)

| ID | Finding | Area |
|---|---|---|
| NTH-1 | Exchange on-premises / EWS not supported | Provider |
| NTH-2 | Historical backfill API (fetch events before `now`) | Sync |
| NTH-3 | Conference link (Google Meet, Zoom, Teams URL) not synced | Functional |
| NTH-4 | Event visibility (`public`/`private`/`confidential`) not synced | Functional |
| NTH-5 | Event color not synced | Functional |
| NTH-6 | Resource / room booking support | Functional |
| NTH-7 | Webhook delivery ordering guarantee to tenant | Webhook |
| NTH-8 | Field-level diff in tenant webhook payload (not just entity IDs) | Webhook |
| NTH-9 | Calendar sharing / ACL change detection | Functional |
| NTH-10 | Cross-region failover strategy | SRE |
| NTH-11 | `tenant_id` denormalized on `events` table for future sharding | Data Model |
| NTH-12 | Batch event creation (single provider API call for N events) | Performance |
| NTH-13 | Webhook payload `delivery_id` for tenant-side idempotency | Webhook |
| NTH-14 | `sync_logs` table partitioned by `created_at` month | Data Model |

---

*Review complete. Total findings: 7 Critical · 21 High · 15 Medium · 14 Nice-to-have.*
