/**
 * SynCal — Event Lifecycle Load Test
 *
 * Phases per calendar (all run in parallel across N calendars):
 *   1.  CREATE  N events (one per day, days 1–N from now)  → API returns 202 (async)
 *   1b. POLL    GET /v1/calendars/:id/events until all creates are visible in DB
 *   2.  UPDATE  those N events (postpone each by 10 minutes)  → 202
 *   3.  DELETE  those N events  → 202
 *   4.  INBOUND WEBHOOK SIM — POST to /v1/webhooks/google with the base64url-encoded
 *                              providerCalendarID as X-Goog-Channel-ID, validating the
 *                              new webhook_channel_id ingress lookup.
 *   5.  WATCH REVOCATION    — (opt-in, SIMULATE_REVOCATION=true) POST to the
 *                              re-register-webhook endpoint, wait, then verify the
 *                              calendar is still operational and no events are stuck
 *                              in pending_inbound after the forced resync.
 *
 * Rate model — batch-per-second (fixes sequential RPS and per-calendar accuracy):
 *   Each calendar VU fires TARGET_RPS_PER_CAL requests CONCURRENTLY every second
 *   via http.batch().  The next batch fires only after the 1-second window closes,
 *   so the actual rate is exactly TARGET_RPS_PER_CAL RPS per calendar regardless of
 *   the number of calendars or providers.  This also means 40 requests are in-flight
 *   simultaneously from the very first second of the test.
 *
 * Both Google and Outlook calendars are supported and tracked separately.
 * 429 responses from any batch request are retried sequentially after the batch
 * completes (outside the 1-second window), with Retry-After back-off.
 *
 * Write endpoints are async (Kafka-backed): they return 202 Accepted immediately.
 * Phase 1b polls the list endpoint until the expected number of events appear,
 * then extracts their IDs for phases 2 and 3.
 *
 * Usage:
 *   k6 run \
 *     -e API_BASE=http://localhost:8080 \
 *     -e API_KEY=cs_live_xxx.yyy \
 *     -e CALENDAR_IDS=cal-google-uuid-1,cal-google-uuid-2 \
 *     -e OUTLOOK_CALENDAR_IDS=cal-outlook-uuid-1,cal-outlook-uuid-2 \
 *     event_lifecycle.js
 *
 * Optional env vars:
 *   TARGET_RPS_PER_CAL      (default: 20)    — concurrent requests fired per second per calendar
 *   EVENTS_PER_CAL          (default: 1000)
 *   MAX_RETRIES             (default: 8)     — retries per request on 429
 *   POLL_TIMEOUT_S          (default: 300)   — seconds to wait for worker to flush creates
 *   POLL_INTERVAL_S         (default: 5)     — seconds between list polls
 *   LIST_LIMIT              (default: 200)   — page size for list endpoint
 *   INBOUND_SIM_COUNT       (default: 10)    — number of inbound webhook pings per calendar in Phase 4
 *   SIMULATE_REVOCATION     (default: false) — enable Phase 5 watch-revocation simulation
 *   REVOCATION_WAIT_S       (default: 30)    — seconds to wait for re-registration + resync to complete
 */

import http    from 'k6/http';
import { check, sleep } from 'k6';
import { Counter, Trend } from 'k6/metrics';

// ─── Configuration ──────────────────────────────────────────────────────────

const API_BASE              = (__ENV.API_BASE             || 'http://localhost:8080').replace(/\/$/, '');
const API_KEY               = __ENV.API_KEY               || '';
const GOOGLE_IDS            = (__ENV.CALENDAR_IDS             || '').split(',').map(s => s.trim()).filter(Boolean);
const OUTLOOK_IDS           = (__ENV.OUTLOOK_CALENDAR_IDS     || '').split(',').map(s => s.trim()).filter(Boolean);
const TARGET_RPS_PER_CAL    = parseInt(__ENV.TARGET_RPS_PER_CAL    || '20',    10);
const EVENTS_PER_CAL        = parseInt(__ENV.EVENTS_PER_CAL        || '1000',  10);
const MAX_RETRIES           = parseInt(__ENV.MAX_RETRIES            || '8',     10);
const POLL_TIMEOUT_S        = parseInt(__ENV.POLL_TIMEOUT_S         || '300',   10);
const POLL_INTERVAL_S       = parseInt(__ENV.POLL_INTERVAL_S        || '5',     10);
const LIST_LIMIT            = parseInt(__ENV.LIST_LIMIT             || '200',   10);
const INBOUND_SIM_COUNT     = parseInt(__ENV.INBOUND_SIM_COUNT      || '10',    10);
const SIMULATE_REVOCATION   = (__ENV.SIMULATE_REVOCATION || 'false').toLowerCase() === 'true';
const REVOCATION_WAIT_S     = parseInt(__ENV.REVOCATION_WAIT_S      || '30',    10);

// Combined calendar list: each entry carries its provider label for tagging.
const CALENDARS = [
  ...GOOGLE_IDS.map(id  => ({ id, provider: 'google'  })),
  ...OUTLOOK_IDS.map(id => ({ id, provider: 'outlook' })),
];

if (CALENDARS.length === 0) {
  throw new Error(
    'At least one calendar ID is required.\n' +
    'Example: k6 run -e CALENDAR_IDS=cal-uuid-1 -e OUTLOOK_CALENDAR_IDS=cal-uuid-2 event_lifecycle.js'
  );
}
if (!API_KEY) {
  throw new Error('API_KEY is required (e.g. cs_live_xxx.yyy)');
}

const N = CALENDARS.length;

// How many 1-second batches are needed per phase (ceiling division).
const BATCHES_PER_PHASE = Math.ceil(EVENTS_PER_CAL / TARGET_RPS_PER_CAL);

// Estimated wall-clock time per phase (best case, no 429 retries):
//   BATCHES_PER_PHASE seconds per phase  +  POLL_TIMEOUT_S worst-case poll
const EST_SECONDS = 3 * BATCHES_PER_PHASE + POLL_TIMEOUT_S;

// ─── k6 options ─────────────────────────────────────────────────────────────
// Flat rate: one VU per calendar, each runs its full lifecycle exactly once.
// All VUs start immediately (no ramp-up) so all calendars begin their first
// batch concurrently at t=0.

export const options = {
  scenarios: {
    event_lifecycle: {
      executor:    'per-vu-iterations',
      vus:         N,          // one VU owns one calendar
      iterations:  1,          // each VU runs the full 5-phase lifecycle once
      maxDuration: '4h',
    },
  },
  thresholds: {
    'http_req_failed{phase:create}':          ['rate<0.10'],
    'http_req_failed{phase:update}':          ['rate<0.10'],
    'http_req_failed{phase:delete}':          ['rate<0.10'],
    'http_req_failed{phase:inbound_webhook}': ['rate<0.05'],
    'http_req_failed{phase:reregister}':      ['rate<0.05'],
  },
};

// ─── Custom metrics ──────────────────────────────────────────────────────────

const eventsCreated        = new Counter('events_created_total');
const eventsUpdated        = new Counter('events_updated_total');
const eventsDeleted        = new Counter('events_deleted_total');
const rl429Total           = new Counter('rate_limit_429_total');
const provider502          = new Counter('provider_502_total');
const createDuration       = new Trend('create_duration_ms',        true);
const updateDuration       = new Trend('update_duration_ms',        true);
const deleteDuration       = new Trend('delete_duration_ms',        true);
const retryBackoffSec      = new Trend('retry_backoff_sec',         true);
const pollSeconds          = new Trend('poll_wait_sec',             true);

// Phase 4 — inbound webhook simulation
const inboundSimOk         = new Counter('inbound_webhook_sim_ok');
const inboundSimFail       = new Counter('inbound_webhook_sim_fail');
const inboundSimDuration   = new Trend('inbound_webhook_sim_duration_ms', true);

// Phase 5 — watch revocation
const revocationSimTotal   = new Counter('revocation_sim_total');
const revocationSimOk      = new Counter('revocation_sim_ok');
const reregisterDuration   = new Trend('reregister_duration_ms',    true);
const pendingAfterRevoke   = new Counter('pending_inbound_after_revocation');

// ─── Helpers ─────────────────────────────────────────────────────────────────

const HEADERS = {
  'X-API-Key':    API_KEY,
  'Content-Type': 'application/json',
};

/**
 * Encode a string using URL-safe base64 (RFC 4648 §5), matching Go's
 * base64.URLEncoding used by googleChannelID() in the backend.
 * Google Watch channel IDs must match [A-Za-z0-9\-_\+/=]+; standard btoa()
 * produces + and / which are allowed, but switching to URL-safe (-/_) keeps
 * the channelID consistent with what the server stores in webhook_channel_id.
 */
function base64UrlEncode(str) {
  return btoa(unescape(encodeURIComponent(str)))
    .replace(/\+/g, '-')
    .replace(/\//g, '_');
}

/**
 * Execute fn(), retrying on 429 up to MAX_RETRIES times.
 * Used for retrying individual requests that got 429 inside a batch.
 */
function withRetry(fn) {
  let res;
  for (let attempt = 0; attempt <= MAX_RETRIES; attempt++) {
    res = fn();
    if (res.status !== 429) break;

    rl429Total.add(1);
    const retryAfterRaw = res.headers['Retry-After'] || res.headers['retry-after'] || '';
    const backoff = retryAfterRaw ? parseFloat(retryAfterRaw) : Math.min(1 * Math.pow(2, attempt), 30);
    retryBackoffSec.add(backoff);

    if (attempt < MAX_RETRIES) {
      console.warn(`[VU ${__VU}] 429 retry — backing off ${backoff.toFixed(1)}s (attempt ${attempt + 1}/${MAX_RETRIES})`);
      sleep(backoff);
    }
  }
  return res;
}

/**
 * Build the JSON body for a create or update request.
 * dayOffset  : which day from now (1 = tomorrow, …)
 * postponeMs : milliseconds to shift start/end (0 for create, 10*60*1000 for update)
 * provider   : 'google' | 'outlook' — included in title for traceability
 */
function eventBody(dayOffset, provider, postponeMs = 0) {
  const start = new Date(Date.now() + dayOffset * 86_400_000 + postponeMs);
  const end   = new Date(start.getTime() + 3_600_000); // 1-hour event
  return JSON.stringify({
    title:        `SynCal Load Test [${provider}] — Day ${dayOffset}`,
    description:  `k6 lifecycle test event. Calendar VU: ${__VU}`,
    location:     'Virtual / Load Test',
    start_time:   start.toISOString(),
    end_time:     end.toISOString(),
    timezone:     'UTC',
    transparency: 'transparent',
    status:       'confirmed',
  });
}

/**
 * Fire a batch of HTTP requests concurrently and return the responses.
 *
 * requests: array of [method, url, body, params] tuples (k6 http.batch format)
 *
 * Any 429 responses are retried sequentially via withRetry() AFTER the batch
 * returns, so they don't block the in-flight concurrent requests.  The function
 * returns the final (possibly retried) response for every input request in the
 * same order.
 */
function fireBatch(requests) {
  // Fire all TARGET_RPS_PER_CAL requests simultaneously.
  const responses = http.batch(requests);

  // Collect 429s and retry them sequentially (rare path — doesn't affect
  // the primary concurrent batch that already completed).
  for (let i = 0; i < responses.length; i++) {
    if (responses[i].status === 429) {
      rl429Total.add(1);
      const [method, url, body, params] = requests[i];
      responses[i] = withRetry(() => http.request(method, url, body, params));
    }
  }

  return responses;
}

/**
 * Poll GET /v1/calendars/:calId/events with pagination until at least `wantCount`
 * events appear, or until POLL_TIMEOUT_S is exceeded.
 * Returns array of event objects (may be fewer than wantCount on timeout).
 */
function pollForEvents(calendarId, wantCount, tag) {
  const deadline = Date.now() + POLL_TIMEOUT_S * 1000;
  let events = [];

  console.log(`[VU ${__VU} | ${tag}] ⏳ Polling for ${wantCount} events (timeout ${POLL_TIMEOUT_S}s) …`);

  while (Date.now() < deadline) {
    events = [];
    let offset = 0;
    let keepPaging = true;

    while (keepPaging) {
      const url = `${API_BASE}/v1/calendars/${calendarId}/events?limit=${LIST_LIMIT}&offset=${offset}`;
      const res = http.get(url, { headers: HEADERS, tags: { phase: 'poll' } });

      if (res.status !== 200) {
        console.warn(`[VU ${__VU} | ${tag}] poll GET returned ${res.status} — will retry`);
        break;
      }

      let body;
      try { body = JSON.parse(res.body); }
      catch (e) { console.warn(`[VU ${__VU} | ${tag}] poll: JSON parse error`); break; }

      const page = Array.isArray(body) ? body : (body.events || body.data || []);
      for (const ev of page) { if (ev.id) events.push(ev); }

      if (page.length === LIST_LIMIT) { offset += LIST_LIMIT; }
      else                            { keepPaging = false; }
    }

    if (events.length >= wantCount) {
      const elapsed = (POLL_TIMEOUT_S * 1000 - (deadline - Date.now())) / 1000;
      console.log(`[VU ${__VU} | ${tag}] ✓ Poll done in ${elapsed.toFixed(1)}s — found ${events.length} events`);
      pollSeconds.add(elapsed);
      return events;
    }

    const remaining = Math.ceil((deadline - Date.now()) / 1000);
    console.log(`[VU ${__VU} | ${tag}] poll: ${events.length}/${wantCount} visible — ${remaining}s left, retrying in ${POLL_INTERVAL_S}s …`);
    sleep(POLL_INTERVAL_S);
  }

  console.warn(`[VU ${__VU} | ${tag}] ⚠ Poll timed out after ${POLL_TIMEOUT_S}s — only ${events.length}/${wantCount} visible`);
  pollSeconds.add(POLL_TIMEOUT_S);
  return events;
}

// Convenience wrapper that returns only IDs (used by phases 2 and 3).
function pollForEventIds(calendarId, wantCount, tag) {
  return pollForEvents(calendarId, wantCount, tag).map(e => e.id);
}

/**
 * Fetch the providerCalendarID for a given internal calendar ID.
 * The detail endpoint returns provider_calendar_id among other fields.
 * Returns '' on any error so the caller can skip provider-specific steps.
 */
function fetchProviderCalendarID(calendarId, tag) {
  const res = http.get(
    `${API_BASE}/v1/calendars/${calendarId}`,
    { headers: HEADERS, tags: { phase: 'setup_detail' } },
  );
  if (res.status !== 200) {
    console.warn(`[VU ${__VU} | ${tag}] fetchProviderCalendarID: GET /v1/calendars/${calendarId} returned ${res.status}`);
    return '';
  }
  try {
    const body = JSON.parse(res.body);
    return body.provider_calendar_id || body.providerCalendarId || '';
  } catch (e) {
    console.warn(`[VU ${__VU} | ${tag}] fetchProviderCalendarID: JSON parse error`);
    return '';
  }
}

// ─── Setup: print run plan ───────────────────────────────────────────────────

export function setup() {
  console.log('');
  console.log('══════════════════════════════════════════════════════════════');
  console.log('  SynCal Event Lifecycle Load Test  (async write path)');
  console.log('──────────────────────────────────────────────────────────────');
  console.log(`  API base          : ${API_BASE}`);
  console.log(`  Google calendars  : ${GOOGLE_IDS.length}`);
  console.log(`  Outlook calendars : ${OUTLOOK_IDS.length}`);
  console.log(`  Total calendars   : ${N}`);
  console.log(`  Events / cal      : ${EVENTS_PER_CAL}`);
  console.log(`  Rate              : ${TARGET_RPS_PER_CAL} RPS/cal — flat, no ramp`);
  console.log(`  Total RPS         : ${N * TARGET_RPS_PER_CAL} (${N} cals × ${TARGET_RPS_PER_CAL})`);
  console.log(`  Concurrency model : ${TARGET_RPS_PER_CAL} requests fired simultaneously each second per calendar`);
  console.log(`  Max retries       : ${MAX_RETRIES} per request (on 429)`);
  console.log(`  Poll timeout      : ${POLL_TIMEOUT_S}s`);
  console.log(`  Est. wall time    : ~${(EST_SECONDS / 60).toFixed(1)} min worst-case`);
  console.log('');
  console.log(`  Phases (parallel across all ${N} calendars):`);
  console.log(`    1.  CREATE  ${EVENTS_PER_CAL} events in ${BATCHES_PER_PHASE} batches of ${TARGET_RPS_PER_CAL}  → 202 Accepted`);
  console.log(`    1b. POLL    list until ${EVENTS_PER_CAL} events appear in DB  (up to ${POLL_TIMEOUT_S}s)`);
  console.log(`    2.  UPDATE  ${EVENTS_PER_CAL} events in ${BATCHES_PER_PHASE} batches of ${TARGET_RPS_PER_CAL}  → 202 Accepted  [+10 min each]`);
  console.log(`    3.  DELETE  ${EVENTS_PER_CAL} events in ${BATCHES_PER_PHASE} batches of ${TARGET_RPS_PER_CAL}  → 202 Accepted`);
  console.log(`    4.  INBOUND WEBHOOK SIM  ${INBOUND_SIM_COUNT} pings/cal — tests webhook_channel_id ingress lookup`);
  console.log(`    5.  WATCH REVOCATION     ${SIMULATE_REVOCATION ? 'ENABLED' : 'disabled (SIMULATE_REVOCATION=true to enable)'}`);
  if (SIMULATE_REVOCATION) {
    console.log(`        re-register-webhook → wait ${REVOCATION_WAIT_S}s → verify no pending_inbound events remain`);
  }
  console.log('');
  console.log('  ℹ  Write endpoints are Kafka-async (202 = enqueued, not done).');
  console.log('     Phase 1b blocks until the outbound worker has flushed all creates.');
  console.log('');
  console.log('  ℹ  Phase 4 exercises the new Google ingress path that looks up');
  console.log('     calendars by webhook_channel_id (base64url-encoded providerCalendarID)');
  console.log('     rather than the internal UUID.  A 200 response means the lookup');
  console.log('     succeeded and the notification was enqueued on Kafka.');
  console.log('');
  console.log('  ⚠  Rate limit pre-flight:');
  console.log(`     Tenant API limit needed : ${N * TARGET_RPS_PER_CAL * 60} RPM  (default: 600 RPM)`);
  console.log(`     Provider quota needed  : ${TARGET_RPS_PER_CAL * 60} RPM/cal   (default: 600 RPM)`);
  console.log('══════════════════════════════════════════════════════════════');
  console.log('');
  return { calendars: CALENDARS };
}

// ─── Main VU function ────────────────────────────────────────────────────────

export default function (data) {
  // VU IDs start at 1; map to 0-indexed calendar list.
  const cal      = data.calendars[(__VU - 1) % N];
  const calId    = cal.id;
  const provider = cal.provider;
  const tag      = `cal=${calId.slice(0, 8)} provider=${provider}`;

  console.log(`[VU ${__VU} | ${tag}] Starting lifecycle — ${EVENTS_PER_CAL} events × 5 phases, ${TARGET_RPS_PER_CAL} concurrent req/s`);

  // ── Phase 1: CREATE ────────────────────────────────────────────────────────
  // Fire TARGET_RPS_PER_CAL CREATE requests concurrently every second.
  // Each second-window fires all requests simultaneously then sleeps the remainder.
  console.log(`[VU ${__VU} | ${tag}] ▶ Phase 1 — CREATE ${EVENTS_PER_CAL} events (${BATCHES_PER_PHASE} batches of ${TARGET_RPS_PER_CAL})`);

  let accepted = 0;

  for (let batchStart = 0; batchStart < EVENTS_PER_CAL; batchStart += TARGET_RPS_PER_CAL) {
    const windowStart = Date.now();
    const batchEnd    = Math.min(batchStart + TARGET_RPS_PER_CAL, EVENTS_PER_CAL);

    // Build all requests for this 1-second window.
    const requests = [];
    for (let day = batchStart + 1; day <= batchEnd; day++) {
      requests.push([
        'POST',
        `${API_BASE}/v1/calendars/${calId}/events`,
        eventBody(day, provider),
        { headers: HEADERS, tags: { phase: 'create', provider } },
      ]);
    }

    // Fire all concurrently — this is the key change from the sequential loop.
    const responses = fireBatch(requests);

    // Record results.
    for (let i = 0; i < responses.length; i++) {
      const res = responses[i];
      const ok = check(res, { 'create: 202 accepted': r => r.status === 202 });
      if (ok) {
        accepted++;
        eventsCreated.add(1, { provider });
        createDuration.add(res.timings.duration, { provider });
      } else {
        if (res.status === 502) provider502.add(1, { provider });
        console.error(`[VU ${__VU} | ${tag}] CREATE failed day=${batchStart + i + 1} status=${res.status} body=${res.body.slice(0, 200)}`);
      }
    }

    // Sleep the remainder of the 1-second window.
    const elapsed = Date.now() - windowStart;
    if (elapsed < 1000) sleep((1000 - elapsed) / 1000);
  }

  console.log(`[VU ${__VU} | ${tag}] ✓ Phase 1 done — ${accepted}/${EVENTS_PER_CAL} accepted`);

  if (accepted === 0) {
    console.error(`[VU ${__VU} | ${tag}] No creates accepted — aborting`);
    return;
  }

  // ── Phase 1b: POLL for event IDs ──────────────────────────────────────────
  console.log(`[VU ${__VU} | ${tag}] ▶ Phase 1b — Polling for ${accepted} events to appear in DB …`);
  const createdIds = pollForEventIds(calId, accepted, tag);
  console.log(`[VU ${__VU} | ${tag}] ✓ Phase 1b done — ${createdIds.length} event IDs ready`);

  if (createdIds.length === 0) {
    console.error(`[VU ${__VU} | ${tag}] No event IDs found after polling — aborting`);
    return;
  }

  // ── Phase 2: UPDATE (postpone 10 minutes) ─────────────────────────────────
  // Same batch-per-second model as Phase 1.
  const updateBatches = Math.ceil(createdIds.length / TARGET_RPS_PER_CAL);
  console.log(`[VU ${__VU} | ${tag}] ▶ Phase 2 — UPDATE ${createdIds.length} events (${updateBatches} batches of ${TARGET_RPS_PER_CAL}, +10 min each)`);

  let updated = 0;

  for (let batchStart = 0; batchStart < createdIds.length; batchStart += TARGET_RPS_PER_CAL) {
    const windowStart = Date.now();
    const batchEnd    = Math.min(batchStart + TARGET_RPS_PER_CAL, createdIds.length);

    const requests = [];
    for (let i = batchStart; i < batchEnd; i++) {
      requests.push([
        'PATCH',
        `${API_BASE}/v1/calendars/${calId}/events/${createdIds[i]}`,
        eventBody(i + 1, provider, 10 * 60 * 1000),   // +10 minutes
        { headers: HEADERS, tags: { phase: 'update', provider } },
      ]);
    }

    const responses = fireBatch(requests);

    for (let i = 0; i < responses.length; i++) {
      const res = responses[i];
      const ok = check(res, { 'update: 202 accepted': r => r.status === 202 });
      if (ok) {
        updated++;
        eventsUpdated.add(1, { provider });
        updateDuration.add(res.timings.duration, { provider });
      } else {
        if (res.status === 502) provider502.add(1, { provider });
        console.error(`[VU ${__VU} | ${tag}] UPDATE failed id=${createdIds[batchStart + i].slice(0, 8)} status=${res.status}`);
      }
    }

    const elapsed = Date.now() - windowStart;
    if (elapsed < 1000) sleep((1000 - elapsed) / 1000);
  }

  console.log(`[VU ${__VU} | ${tag}] ✓ Phase 2 done — ${updated}/${createdIds.length} updates accepted`);

  // ── Phase 3: DELETE ────────────────────────────────────────────────────────
  const deleteBatches = Math.ceil(createdIds.length / TARGET_RPS_PER_CAL);
  console.log(`[VU ${__VU} | ${tag}] ▶ Phase 3 — DELETE ${createdIds.length} events (${deleteBatches} batches of ${TARGET_RPS_PER_CAL})`);

  let deleted = 0;

  for (let batchStart = 0; batchStart < createdIds.length; batchStart += TARGET_RPS_PER_CAL) {
    const windowStart = Date.now();
    const batchEnd    = Math.min(batchStart + TARGET_RPS_PER_CAL, createdIds.length);

    const requests = [];
    for (let i = batchStart; i < batchEnd; i++) {
      requests.push([
        'DELETE',
        `${API_BASE}/v1/calendars/${calId}/events/${createdIds[i]}`,
        null,
        { headers: HEADERS, tags: { phase: 'delete', provider } },
      ]);
    }

    const responses = fireBatch(requests);

    for (let i = 0; i < responses.length; i++) {
      const res = responses[i];
      const ok = check(res, { 'delete: 202 accepted': r => r.status === 202 });
      if (ok) {
        deleted++;
        eventsDeleted.add(1, { provider });
        deleteDuration.add(res.timings.duration, { provider });
      } else {
        if (res.status === 502) provider502.add(1, { provider });
        console.error(`[VU ${__VU} | ${tag}] DELETE failed id=${createdIds[batchStart + i].slice(0, 8)} status=${res.status}`);
      }
    }

    const elapsed = Date.now() - windowStart;
    if (elapsed < 1000) sleep((1000 - elapsed) / 1000);
  }

  console.log(`[VU ${__VU} | ${tag}] ✓ Phase 3 done — ${deleted}/${createdIds.length} deletes accepted`);

  // ── Phase 4: Inbound webhook simulation ───────────────────────────────────
  // Exercises the new ingress lookup path introduced for watch revocation:
  //   - Google: the channel ID is now base64url(providerCalendarID), stored in
  //     webhook_channel_id.  The ingress does WHERE webhook_channel_id = $1 and
  //     falls back to WHERE id = $1 for pre-migration records.
  //   - Outlook: lookup is by subscription_id (unchanged); we skip simulation.
  //
  // We send X-Goog-Channel-Token intentionally empty so the token check is
  // bypassed (the ingress only rejects on mismatch when both sides are non-empty).
  // The expected response is 200 "received" if the channel ID resolves correctly.
  console.log(`[VU ${__VU} | ${tag}] ▶ Phase 4 — Inbound webhook simulation (${INBOUND_SIM_COUNT} pings)`);

  if (provider === 'google') {
    // Fetch providerCalendarID so we can compute the channelID the backend expects.
    const provCalID = fetchProviderCalendarID(calId, tag);

    if (!provCalID) {
      console.warn(`[VU ${__VU} | ${tag}] Phase 4: could not fetch provider_calendar_id — skipping inbound simulation`);
    } else {
      const channelID = base64UrlEncode(provCalID);
      console.log(`[VU ${__VU} | ${tag}] Phase 4: providerCalendarID=${provCalID} → channelID=${channelID}`);

      for (let ping = 0; ping < INBOUND_SIM_COUNT; ping++) {
        const res = http.post(
          `${API_BASE}/v1/webhooks/google`,
          null,
          {
            headers: {
              'X-Goog-Channel-ID':        channelID,
              'X-Goog-Resource-State':    'exists',
              'X-Goog-Resource-ID':       `resource-sim-${ping}`,
              'X-Goog-Resource-URI':      `https://www.googleapis.com/calendar/v3/calendars/${encodeURIComponent(provCalID)}/events`,
              'X-Goog-Channel-Expiration': new Date(Date.now() + 7 * 86_400_000).toUTCString(),
            },
            tags: { phase: 'inbound_webhook', provider },
          },
        );

        const ok = check(res, {
          'inbound_webhook: 200 received': r => r.status === 200,
        });

        if (ok) {
          inboundSimOk.add(1, { provider });
          inboundSimDuration.add(res.timings.duration, { provider });
        } else {
          inboundSimFail.add(1, { provider });
          console.error(`[VU ${__VU} | ${tag}] Phase 4 ping ${ping + 1} failed status=${res.status} body=${(res.body || '').slice(0, 200)}`);
        }

        // Small pause between pings — no need to hammer the ingress.
        sleep(0.1);
      }

      console.log(`[VU ${__VU} | ${tag}] ✓ Phase 4 done — ${INBOUND_SIM_COUNT} pings sent for channelID=${channelID}`);
    }
  } else {
    console.log(`[VU ${__VU} | ${tag}] Phase 4: provider=${provider} — Outlook subscription_id lookup is unchanged, skipping simulation`);
  }

  // ── Phase 5: Watch revocation simulation (opt-in) ─────────────────────────
  // Calls POST /v1/calendars/:id/re-register-webhook to simulate unexpected
  // watch revocation recovery.  The endpoint:
  //   1. Terminates the running CalendarSyncWorkflow
  //   2. Starts a fresh one which runs RegisterWebhookActivity (re-subscribes with
  //      the providerCalendarID-based channelID) then SyncCalendarMailboxActivity
  //      (full resync: hash-compares all events, dispatches inbound conflict
  //      webhooks if inbound is enabled, re-sends all pending_inbound events).
  //
  // After waiting REVOCATION_WAIT_S seconds for the fresh workflow to complete its
  // first full sync, we poll the events list and count any remaining pending_inbound
  // events — there should be none once the resync + webhook dispatch has finished.
  if (!SIMULATE_REVOCATION) {
    console.log(`[VU ${__VU} | ${tag}] Phase 5: watch revocation simulation disabled (SIMULATE_REVOCATION=true to enable)`);
  } else {
    console.log(`[VU ${__VU} | ${tag}] ▶ Phase 5 — Watch revocation simulation`);
    revocationSimTotal.add(1, { provider });

    const reregStart = Date.now();
    const reregRes = http.post(
      `${API_BASE}/v1/calendars/${calId}/re-register-webhook`,
      null,
      { headers: HEADERS, tags: { phase: 'reregister', provider } },
    );
    reregisterDuration.add(Date.now() - reregStart, { provider });

    const reregOk = check(reregRes, {
      'reregister: 2xx': r => r.status >= 200 && r.status < 300,
    });

    if (!reregOk) {
      console.error(`[VU ${__VU} | ${tag}] Phase 5: re-register-webhook failed status=${reregRes.status} body=${(reregRes.body || '').slice(0, 200)}`);
    } else {
      console.log(`[VU ${__VU} | ${tag}] Phase 5: re-registration accepted (${reregRes.status}) — waiting ${REVOCATION_WAIT_S}s for resync …`);

      // Wait for the fresh CalendarSyncWorkflow to complete its first full resync.
      // HandleWatchRevocationActivity clears the sync token, resets
      // pending_inbound webhook_notified_at, re-registers the watch, then
      // SyncCalendarMailboxActivity does a full hash-compare resync and dispatches
      // all pending_inbound events to the tenant's configured webhooks.
      sleep(REVOCATION_WAIT_S);

      // Verify: poll and count events still stuck in pending_inbound.
      // After a successful revocation resync there should be zero (all dispatched).
      const eventsAfter = pollForEvents(calId, 0, tag);
      let pendingCount = 0;
      for (const ev of eventsAfter) {
        if (ev.sync_state === 'pending_inbound') pendingCount++;
      }

      if (pendingCount > 0) {
        console.warn(`[VU ${__VU} | ${tag}] Phase 5: ${pendingCount} event(s) still pending_inbound after resync — may need more time or webhook dispatch failed`);
        pendingAfterRevoke.add(pendingCount, { provider });
      } else {
        console.log(`[VU ${__VU} | ${tag}] ✓ Phase 5: no pending_inbound events — revocation resync complete`);
        revocationSimOk.add(1, { provider });
      }
    }
  }

  console.log(`[VU ${__VU} | ${tag}] ═ Lifecycle complete for ${calId} (${provider})`);
}

// ─── Summary ──────────────────────────────────────────────────────────────────

export function handleSummary(data) {
  const m    = data.metrics;
  const val  = key => m[key]?.values?.count    ?? 0;
  const p95  = key => (m[key]?.values?.['p(95)'] ?? 0).toFixed(0);
  const p50  = key => (m[key]?.values?.['p(50)'] ?? 0).toFixed(0);
  const mean = key => (m[key]?.values?.mean      ?? 0).toFixed(1);

  const created  = val('events_created_total');
  const updated  = val('events_updated_total');
  const deleted  = val('events_deleted_total');
  const hits429  = val('rate_limit_429_total');
  const hits502  = val('provider_502_total');
  const expected = N * EVENTS_PER_CAL;

  const gCreated = val('events_created_total{provider:google}');
  const gUpdated = val('events_updated_total{provider:google}');
  const gDeleted = val('events_deleted_total{provider:google}');
  const oCreated = val('events_created_total{provider:outlook}');
  const oUpdated = val('events_updated_total{provider:outlook}');
  const oDeleted = val('events_deleted_total{provider:outlook}');

  const gExpected = GOOGLE_IDS.length  * EVENTS_PER_CAL;
  const oExpected = OUTLOOK_IDS.length * EVENTS_PER_CAL;

  const ibOk       = val('inbound_webhook_sim_ok');
  const ibFail     = val('inbound_webhook_sim_fail');
  const ibTotal    = ibOk + ibFail;
  const revTotal   = val('revocation_sim_total');
  const revOk      = val('revocation_sim_ok');
  const pendingRem = val('pending_inbound_after_revocation');

  const pct = (n, total) => total > 0 ? ((n / total) * 100).toFixed(1) : '0.0';

  return {
    stdout: `
══════════════════════════════════════════════════════════════════
  SynCal Event Lifecycle — Results  (async write path)
──────────────────────────────────────────────────────────────────
  Google calendars : ${GOOGLE_IDS.length}   Outlook calendars : ${OUTLOOK_IDS.length}
  Events/cal       : ${EVENTS_PER_CAL}     Rate: ${TARGET_RPS_PER_CAL} concurrent req/s per calendar

  Overall (${expected} expected per phase)
  ──────────────────────────────────────────────────────────────
  CREATE (202)   ${String(created).padEnd(6)}  ${pct(created, expected).padStart(5)}%   429 retries: ${hits429}   502 errors: ${hits502}
  UPDATE (202)   ${String(updated).padEnd(6)}  ${pct(updated, expected).padStart(5)}%
  DELETE (202)   ${String(deleted).padEnd(6)}  ${pct(deleted, expected).padStart(5)}%

  Google (${gExpected} expected)         Outlook (${oExpected} expected)
  ──────────────────────────────────────────────────────────────
  CREATE   ${String(gCreated).padEnd(6)}  ${pct(gCreated, gExpected).padStart(5)}%        CREATE   ${String(oCreated).padEnd(6)}  ${pct(oCreated, oExpected).padStart(5)}%
  UPDATE   ${String(gUpdated).padEnd(6)}  ${pct(gUpdated, gExpected).padStart(5)}%        UPDATE   ${String(oUpdated).padEnd(6)}  ${pct(oUpdated, oExpected).padStart(5)}%
  DELETE   ${String(gDeleted).padEnd(6)}  ${pct(gDeleted, gExpected).padStart(5)}%        DELETE   ${String(oDeleted).padEnd(6)}  ${pct(oDeleted, oExpected).padStart(5)}%

  Enqueue latency (API → 202, per individual request in batch)   p50      p95
  ────────────────────────────────────────────────────────────────────────────
  Create                                                        ${p50('create_duration_ms').padStart(6)}ms   ${p95('create_duration_ms').padStart(6)}ms
  Update                                                        ${p50('update_duration_ms').padStart(6)}ms   ${p95('update_duration_ms').padStart(6)}ms
  Delete                                                        ${p50('delete_duration_ms').padStart(6)}ms   ${p95('delete_duration_ms').padStart(6)}ms

  Worker flush wait (poll for DB visibility)
  ────────────────────────────────────────────────────────────────────────────
  Avg poll wait                                                 : ${mean('poll_wait_sec')}s
  p95 poll wait                                                 : ${p95('poll_wait_sec')}s

  Phase 4 — Inbound webhook simulation (Google only)
  ────────────────────────────────────────────────────────────────────────────
  Pings sent       : ${ibTotal}   OK: ${ibOk}   Failed: ${ibFail}   Success rate: ${pct(ibOk, ibTotal || 1)}%
  Ingress latency  : p50 ${p50('inbound_webhook_sim_duration_ms').padStart(5)}ms   p95 ${p95('inbound_webhook_sim_duration_ms').padStart(5)}ms
  (Tests webhook_channel_id lookup: GET /v1/calendars/:id → base64url(providerCalendarID) → 200)

  Phase 5 — Watch revocation simulation${SIMULATE_REVOCATION ? '' : ' (disabled)'}
  ────────────────────────────────────────────────────────────────────────────
  Revocations triggered  : ${revTotal}
  Clean resyncs          : ${revOk}   (0 pending_inbound remaining after resync)
  Events still pending   : ${pendingRem}  (non-zero = resync incomplete or dispatch failed)
  Re-register latency    : p50 ${p50('reregister_duration_ms').padStart(5)}ms   p95 ${p95('reregister_duration_ms').padStart(5)}ms

  Rate-limit retries (429 total)   : ${hits429}
  Avg retry back-off               : ${mean('retry_backoff_sec')}s
  Provider errors (502 total)      : ${hits502}
══════════════════════════════════════════════════════════════════
`,
  };
}
