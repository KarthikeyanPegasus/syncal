# Domain Understanding: Distributed Calendar Sync & Scheduling Infrastructure

This document serves as the primary domain reference for the Calendar Sync & Scheduling Infrastructure Platform. It explains the core concepts of calendar synchronization, third-party API integration, unified data modeling, and the logic required to build a scheduling intelligence engine.

---

## 1. The Core Problem Space

Calendar integration is notoriously difficult for engineering teams to build and scale. The complexity arises from three primary dimensions:

1.  **API Fragmentation:** Google Calendar, Microsoft Outlook/Office 365, Apple iCloud, and CalDAV use completely different protocols, data formats (JSON vs. XML/iCal), and authorization flows.
2.  **State Synchronization at Scale:** Keeping a local database in near-real-time sync with millions of remote, active mailboxes requires handling heavy webhook traffic, token expirations, and strict rate limits without losing consistency.
3.  **Scheduling Logic Complexity:** Finding when people are free involves processing complex recurring event rules (RRULEs), handling daylight savings time transitions across multiple time zones, injecting buffer times, and supporting multi-user scheduling models (e.g., Round-Robin, Collective).

---

## 2. Sync Architecture Concepts

To build a resilient calendar sync engine, the system must support two sync directions: **Inbound Sync** (fetching changes from the provider to our database) and **Outbound Sync** (pushing writes from our database to the provider).

### Inbound Synchronization Mechanisms

```mermaid
sequenceDiagram
    participant Provider as Calendar Provider (Google/MS)
    participant Ingress as Webhook Ingress Service
    participant Queue as Cloud Pub/Sub
    participant Consumer as Pub/Sub Signal Consumer
    participant Cadence as Cadence Cluster
    participant Worker as Go Cadence Worker
    participant Db as PostgreSQL

    Provider->>Ingress: Push Notification (Resource Changed)
    Ingress-->>Provider: 200 OK (Immediate Ack)
    Ingress->>Queue: Publish Notification Payload
    Queue->>Consumer: Consume Payload
    Consumer->>Cadence: Signal Workflow (CalendarID)
    Cadence->>Worker: Dispatch Sync Mailbox Activity
    Worker->>Db: Fetch Sync Token & Credentials
    Worker->>Provider: Fetch Changes (Delta Query with Token)
    Provider-->>Worker: Return Deltas + New Sync Token
    Worker->>Db: Apply Deltas (Upsert/Delete) & Save New Sync Token
```

#### A. Webhooks (Push-Based Sync)
*   **How it works:** The platform registers a listener URL (webhook) with the calendar provider for a specific calendar. When an event is created, modified, or deleted, the provider sends an HTTP POST request to the webhook URL.
*   **Pros:** Near-real-time updates; extremely low idle resource consumption compared to constant polling.
*   **Cons:** Delivery is not guaranteed (at-least-once semantics); webhooks can arrive out of order; subscription channels expire (e.g., Google watches expire in 7 days; Microsoft Graph subscriptions expire in ~3 days) and must be actively renewed.

#### B. Polling (Pull-Based Sync)
*   **How it works:** The system periodically queries the provider's API for changes.
*   **When to use:** 
    1.  *Safety Net:* A background worker polls every 12–24 hours to catch any changes missed due to dropped webhooks.
    2.  *Unsupported Providers:* Read-only iCalendar (.ics) feeds do not support webhooks; they must be polled.
*   **Implementation:** Must use cache headers (`ETag`, `Last-Modified`) to fetch files only when modified, returning a `304 Not Modified` to save bandwidth.

#### C. Incremental Sync (Delta Queries)
To avoid downloading a user's entire calendar history on every update, providers supply delta sync mechanisms:
*   **Sync Tokens (Google/CalDAV) / Delta Links (Microsoft):** On the initial sync, the provider returns all active events and a token. In subsequent requests, passing this token returns only events changed *since* the token was generated.
*   **Handling `410 Gone` (Token Expiry):** Sync tokens can expire due to database cleanups or long periods of inactivity. When a provider returns a `410 Gone` or `InvalidSyncToken` error, the engine must catch it, delete the local cached events, clear the sync token, and trigger a fresh **Full Sync**.

---

## 3. Conflict Resolution & Concurrency Control

When sync events are processed asynchronously, race conditions can occur. For example, a user makes an edit on their phone (triggering a webhook) and simultaneously makes an edit in our app (triggering an outbound write).

To handle this, the sync engine utilizes two mechanisms:

1.  **Distributed Lock Manager (DLM):** 
    We use Redis-based locking (`Redlock`) to ensure that only one worker can process synchronization jobs for a given calendar ID at any single point in time. If a webhook arrives while a sync is in progress, the job is queued or deferred.
2.  **Optimistic Concurrency Control (OCC):**
    *   **Provider-side:** We store the provider's native version identifiers (Google's `etag` or Microsoft's `changeKey`). When writing back to the provider, we include this identifier. If the event changed on the provider in the meantime, the API call fails, prompting us to re-sync.
    *   **Database-side:** PostgreSQL updates utilize sequence numbers (`version_id`) or last-modified checks to prevent older, out-of-order webhook payloads from overwriting newer local edits.

---

## 4. Unified Calendar Data Schema

To support multiple providers, the database must map provider-specific payloads into a single, normalized schema. 

### Core Schema Normalization Model

```mermaid
erDiagram
    Account ||--o{ Calendar : owns
    Calendar ||--o{ Event : contains
    Event ||--o{ Attendee : has
    Event ||--o{ RecurrenceException : overrides

    Account {
        uuid id PK
        string provider "google | outlook | caldav"
        string email
        string access_token
        string refresh_token
        timestamp token_expires_at
        string encrypted_credentials
    }
    Calendar {
        uuid id PK
        string provider_calendar_id
        string name
        boolean is_primary
        string sync_token
        timestamp last_synced_at
        timestamp webhook_expires_at
    }
    Event {
        uuid id PK
        string provider_event_id
        string title
        text description
        timestamp start_time "UTC"
        timestamp end_time "UTC"
        string timezone
        string status "confirmed | tentative | cancelled"
        string recurrence_rule "RRULE string"
        string recurring_event_id "Self-reference link"
        integer version_id
    }
    Attendee {
        uuid id PK
        string email
        string name
        string response_status "accepted | declined | tentative | needsAction"
        boolean is_organizer
    }
```

### Recurring Events (RRULEs) & Exceptions
Recurring events are represented by a single master event containing an `RRULE` (RFC 5545 string defining frequency, intervals, etc.). 
*   **Expansion:** To calculate availability, the scheduling engine must expand the `RRULE` into individual instances within a queried window (e.g., the next 30 days).
*   **Exceptions:** If a user moves one specific instance of a recurring meeting (e.g., moving the Tuesday meeting to Wednesday for this week only), the provider creates a **Recurrence Exception**. 
    - The exception event references the master event (`recurring_event_id`).
    - The master event's RRULE continues to calculate other instances, but the scheduling engine must omit the original occurrence date and substitute the exception event's parameters.

---

## 5. Scheduling Intelligence Engine

Scheduling intelligence represents the logic built *on top* of the sync data to allow external clients to book meetings.

```
                  +-----------------------------------+
                  |       Booking API Request         |
                  +-----------------------------------+
                                    |
                                    v
                  +-----------------------------------+
                  |    Load Host Availability Rules   |
                  | (Working Hours, Buffers, Notice)  |
                  +-----------------------------------+
                                    |
                                    v
                  +-----------------------------------+
                  |     Fetch Host Busy Times         |
                  | (Consolidated local DB + live check)|
                  +-----------------------------------+
                                    |
                                    v
                  +-----------------------------------+
                  |      Time Zone Normalization      |
                  |     (Convert all to UTC)          |
                  +-----------------------------------+
                                    |
                                    v
                  +-----------------------------------+
                  |      Generate Free Slots          |
                  |  (Apply Union, Buffers, RRules)   |
                  +-----------------------------------+
                                    |
                                    v
                  +-----------------------------------+
                  |      Return Available Slots       |
                  +-----------------------------------+
```

### A. Availability & Free/Busy Calculations
To determine when a user is free, the engine performs the following steps:
1.  **Determine the Search Window:** Define the start and end ranges (e.g., May 26 to June 9).
2.  **Apply Work Hours Mask:** Create a grid of available time based on the host's configured working hours (e.g., Mon–Fri, 9:00 AM–5:00 PM in their local timezone).
3.  **Overlay Busy Events:** Fetch all events marked as "busy" (`status != 'cancelled'`) from all of the host's connected calendars.
4.  **Subtract Buffers:** For each busy event, expand its block by subtracting pre-meeting buffer time from its start time and adding post-meeting buffer time to its end time (e.g., a 15-minute buffer transforms a 10:00–11:00 meeting into a 9:45–11:15 busy block).
5.  **Apply Minimum Notice:** Zero out any slots within the configured minimum notice period (e.g., if set to 4 hours, no slots can be booked within the next 4 hours from the current time).
6.  **Find Intersections:** The remaining slots within the working hours mask represent the host's free time.

### B. Time Zone Normalization
*   All event start and end times must be stored in the database in **UTC**.
*   When calculating availability, the working hours profile of the host is stored in the host's **local time zone** (e.g., `America/New_York`).
*   The engine must dynamically convert the working hours boundary to UTC for each specific date, correctly accounting for Daylight Saving Time (DST) changes utilizing the IANA time zone database.

### C. Multi-Host Booking Logic
The platform must support advanced routing and scheduling configurations:

*   **Collective Scheduling (AND):**
    - *Goal:* Book a meeting where *all* hosts are present.
    - *Logic:* Calculate the free/busy slots for Host A, Host B, and Host C independently. Perform an intersection operation on their free slots: `Free = Free(A) ∩ Free(B) ∩ Free(C)`.
*   **Round-Robin Scheduling (OR):**
    - *Goal:* Book a meeting with *one* available host from a group (e.g., assigning sales leads).
    - *Logic:* Find the union of available slots across all hosts: `Available = Free(A) ∪ Free(B) ∪ Free(C)`.
    - *Routing/Distribution:* When a user selects a slot, the system must assign the meeting to a host. To do this fairly:
        1. Filter to hosts who are free at that selected time.
        2. Assign using **Fair Distribution** (prioritize the host with the lowest number of meetings assigned in the current period) or **Weighted Distribution** (assign based on pre-defined percentages).
