# Provider Integration & Rate Limit Constraints Specification

This document details the API-level constraints, synchronization protocols, webhook structures, and rate-limiting patterns for the Google Calendar API, Microsoft Graph (Outlook) API, CalDAV (Apple iCloud), and read-only iCal (.ics) subscription feeds.

---

## 1. Google Calendar API Integration

Google Calendar uses REST APIs with JSON payloads. Incremental sync is built directly into their standard event list requests.

### A. Authorization
*   **Protocol:** OAuth 2.0
*   **Scopes:**
    - Read-only: `https://www.googleapis.com/auth/calendar.readonly`
    - Read-Write: `https://www.googleapis.com/auth/calendar`
*   **Token Refresh:** Access tokens expire in 3,600 seconds (1 hour). Refresh tokens must be stored securely.

### B. Synchronization Protocol (Sync Tokens)
*   **Initial Sync (Bootstrap):**
    - Call: `GET /calendars/{calendarId}/events?maxResults=250&singleEvents=false`
    - Iterate through pages using `nextPageToken`.
    - The final page contains a `nextSyncToken` field. Save this token in the DB.
*   **Incremental Sync (Deltas):**
    - Call: `GET /calendars/{calendarId}/events?syncToken={syncToken}`
    - The response returns only events added, modified, or deleted (marked as `"status": "cancelled"`) since the token was issued.
    - Save the new `nextSyncToken` returned on the final page.
*   **Handling `410 Gone` (Token Expiry):**
    - If the sync token is too old or invalid, Google returns an HTTP 410 error code.
    - **Remediation:** Remove local cache events for this calendar, wipe `sync_token` from the database, and execute a fresh **Initial Sync**.

### C. Webhooks (Push Notifications)
*   **Subscription Call:**
    ```http
    POST https://www.googleapis.com/calendar/v3/calendars/{calendarId}/events/watch
    Authorization: Bearer {access_token}
    Content-Type: application/json

    {
      "id": "{channel_uuid}",
      "type": "web_hook",
      "address": "https://api.syncal.io/v1/webhooks/google",
      "params": {
        "ttl": "604800" -- Request maximum lifetime (7 days)
      }
    }
    ```
*   **Channel Management:** Google webhooks expire after a maximum of **7 days**. 
    - The `webhook_expires_at` timestamp is saved.
    - A daily background worker runs via Cloud Tasks to re-register ("renew") channels expiring in the next 24 hours. The old channel is left to die, and the new `channel_id` is registered.
*   **Webhook Ingress Header Structure:**
    - `X-Goog-Channel-ID`: The ID we sent during creation (`channel_uuid`).
    - `X-Goog-Resource-ID`: Google's internal resource identifier.
    - `X-Goog-Resource-State`: `exists` (event created/modified) or `not_exists` (calendar deleted).
    - *Note:* Webhook payloads are empty. They act as a trigger to run a sync task.

### D. Rate Limits & Quotas
*   **Default Quotas:** 1,000,000 queries per day per developer project; 500 queries per 100 seconds per user.
*   **Error Handling:**
    - Google returns `403 Forbidden` with reason `rateLimitExceeded` or `userRateLimitExceeded`, or `429 Too Many Requests`.
    - **Backoff Strategy:** Enforce an exponential backoff retry in the Go worker with jitter:
      $$T_{\text{wait}} = 2^{\text{attempt}} \times 1\text{s} + \text{RandomJitter}(0, 1000\text{ms})$$
      Max attempts = 5. If limit is hit, queue the sync job back into Cloud Tasks with a delay.

---

## 2. Microsoft Graph API (Outlook Calendar)

Microsoft Graph provides a unified endpoint for Office 365 and Outlook.com mailboxes.

### A. Authorization
*   **Protocol:** OAuth 2.0 (v2.0 endpoint)
*   **Scopes:**
    - Read-only: `Calendars.Read`
    - Read-Write: `Calendars.ReadWrite`
*   **Token Refresh:** Access tokens expire in 60–90 minutes.

### B. Synchronization Protocol (Delta Queries)
*   **Initial Sync (Bootstrap):**
    - Call: `GET /users/{userId}/calendars/{calendarId}/events/delta?$select=subject,description,start,end,recurrence,responseStatus`
    - Follow pagination links (`@odata.nextLink`).
    - The final page contains a `@odata.deltaLink` which contains a state token. Save this string.
*   **Incremental Sync (Deltas):**
    - Call: `GET {saved_deltaLink}` (the delta token is embedded in the link).
    - Returns only created, updated, or deleted events (represented as `{"@removed": {"reason": "deleted"}}`).
    - Store the new `@odata.deltaLink`.
*   **Delta Sync Failure:**
    - If Microsoft returns `ErrorInvalidDeltaToken`, the sync state is lost. Revert to a full sync.

### C. Webhooks (Subscriptions)
*   **Subscription Call:**
    ```http
    POST https://graph.microsoft.com/v1.0/subscriptions
    Authorization: Bearer {access_token}
    Content-Type: application/json

    {
      "changeType": "created,updated,deleted",
      "notificationUrl": "https://api.syncal.io/v1/webhooks/outlook",
      "resource": "users/{userId}/calendars/{calendarId}/events",
      "expirationDateTime": "2026-05-29T11:00:00Z", -- Max ~3 days
      "clientState": "{secret_validation_token}"
    }
    ```
*   **Handshake Protocol:** 
    - Upon creation, Microsoft Graph immediately sends an HTTP POST request containing a `validationToken` query parameter to the `notificationUrl`.
    - The Ingress service **must** return an HTTP 200 OK containing the plain text token within **5 seconds**.
*   **Channel Management:** Subscriptions expire after **4230 minutes (~2.9 days)**.
    - We renew active subscriptions by issuing a `PATCH` request to the subscription endpoint before the expiration time:
      `PATCH /subscriptions/{subscriptionId}` containing only `{ "expirationDateTime": "new_iso_timestamp" }`.

### D. Rate Limits & Quotas
*   **Concurrency Limits:** Typically 4 requests per second per mailbox, with a burst capacity of 10,000 requests per 10 minutes app-wide.
*   **Throttling Behavior:**
    - Microsoft returns HTTP `429 Too Many Requests`.
    - The response includes a `Retry-After` header specifying the delay in seconds.
    - **Remediation:** The Go Sync Worker parses `Retry-After`, sets a Redis key block (`throttle:outlook:{mailbox_id}`) for that duration, and schedules a retry in Cloud Tasks.

---

## 3. CalDAV Protocol (Apple iCloud & CalDAV Servers)

CalDAV is an extension of WebDAV (RFC 4791) using XML payloads. Apple iCloud Calendar uses CalDAV.

### A. Authorization
*   **iCloud Protocol:** Basic Authentication using the user's iCloud email and an **App-Specific Password** (generated via Apple ID settings).
*   **Generic CalDAV:** OAuth 2.0 (Google/Nextcloud) or Basic Auth.

### B. Synchronization Protocol (RFC 6578 Sync-Collection)
CalDAV performs incremental syncing using the `sync-collection` WebDAV report query.

*   **Initial Discovery:**
    - Call a `PROPFIND` report on the user's calendar home set to discover calendar collection URIs.
*   **Incremental Sync (WebDAV REPORT):**
    - Post an XML payload to the calendar URI:
      ```xml
      REPORT /calendars/{userId}/{calendarId}/ HTTP/1.1
      Depth: 1
      Content-Type: application/xml

      <d:sync-collection xmlns:d="DAV:">
        <d:sync-token>{stored_sync_token}</d:sync-token>
        <d:sync-level>1</d:sync-level>
        <d:prop>
          <d:getetag />
          <cal:calendar-data xmlns:cal="urn:ietf:params:xml:ns:caldav" />
        </d:prop>
      </d:sync-collection>
      ```
    - *Response:* The server returns changed resources with their current `ETag` and `<calendar-data>` (in iCalendar `.ics` text format), along with a new `<sync-token>` tag.
    - *Token Expiry:* If the server returns a `403` or `404` error indicating the sync token is expired, fall back to a full `PROPFIND` scan to fetch all `ETags` and sync the calendar from scratch.

### C. Webhooks & Polling
*   **Constraint:** CalDAV (and Apple iCloud) does not offer a public webhook/subscription standard for external integrations.
*   **Polling Rules:**
    - We must pull changes. To minimize backend load and stay compliant, use a **Dynamic Polling Scheduler** implemented in Go:
      - *Active user:* Poll every 15 minutes.
      - *Idle user (no booking visits or sync writes in > 7 days):* Degrade polling interval to every 2 hours.
      - *Suspended account:* Stop polling.

---

## 4. Read-Only iCalendar (.ics) Subscriptions

Many users want to import read-only calendars (e.g., co-parenting schedules, sports team matches) using a public HTTP URL pointing to an `.ics` file.

### A. Polling Protocol & Cache Tuning
Since `.ics` files can be large (containing thousands of events) and hosts have limited bandwidth, the platform must use caching headers to prevent downloading unchanged feeds.

1.  **Retrieval Headers:**
    When polling the subscription URL, the client must send:
    - `If-None-Match`: Set to the stored `ETag` string returned by the last successful fetch.
    - `If-Modified-Since`: Set to the stored `Last-Modified` HTTP header value returned by the last successful fetch.
2.  **Server Response Code `304 Not Modified`:**
    - If the remote server responds with `304 Not Modified`, the engine immediately terminates the job, marking it as a successful sync with 0 changes.
3.  **Parsing & Deduplication:**
    - If the server returns `200 OK`, the engine downloads and parses the `.ics` string.
    - The parser looks for the `UID` parameter of each `VEVENT` block.
    - If an event is missing in the new `.ics` file compared to our DB but was in the previous feed, it is marked as `cancelled` or deleted.

### B. Suggested Refresh Interval (`REFRESH-INTERVAL`)
*   The iCalendar file can suggest a polling frequency using **RFC 7986** property `REFRESH-INTERVAL`:
    `REFRESH-INTERVAL;VALUE=DURATION:PT4H` (which suggests a 4-hour refresh window).
*   **Safety Threshold:** The scheduling worker parses this property, but ignores it if it is less than **1 hour** to protect our system from executing high-frequency polling. If not specified, default to a **6-hour** polling interval.
