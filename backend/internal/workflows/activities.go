package workflows

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	cadence "go.uber.org/cadence"
	"go.uber.org/cadence/activity"

	"github.com/go-redis/redis/v8"
	"github.com/spidey/syncal/internal/auth"
	"github.com/spidey/syncal/internal/canonical"
	"github.com/spidey/syncal/internal/models"
	"github.com/spidey/syncal/internal/providers"
	"github.com/spidey/syncal/internal/ratelimit"
	"github.com/spidey/syncal/internal/webhooks"
)

// ErrCalendarNotFound is a non-retryable Cadence custom error returned when
// the calendar row cannot be found in the database. It signals orphaned
// workflows (e.g. after a DB reset) to terminate instead of retrying forever.
const ErrCalendarNotFound = "CalendarNotFoundError"

// inboundChange records a single event that was created, updated, or deleted
// during a sync run so per-event tenant webhooks can be dispatched after commit.
type inboundChange struct {
	id              string // internal UUID from the events table
	providerEventID string
	deleted         bool
}

// Activities holds references to databases and cache clients required for workflow tasks.
type Activities struct {
	DB               *sql.DB
	RDB              *redis.Client
	PlatformDefaults map[string]auth.OAuthCredentials
}

// googleChannelID builds a unique Google Watch channel ID for the given calendar.
// A random 8-byte nonce is appended to guarantee uniqueness across registrations.
// Google rejects WatchCalendar calls whose channel ID is already held by an
// active watch (400 "channelIdNotUnique"), which happens when stop + re-register
// races or when StopWatchChannel fails silently and the old channel is still live.
func googleChannelID(providerCalendarID string) string {
	nonce := make([]byte, 8)
	_, _ = rand.Read(nonce)
	return base64.URLEncoding.EncodeToString([]byte(providerCalendarID)) + "-" + hex.EncodeToString(nonce)
}

// webhookBaseURL returns the public base URL for the ingress webhook endpoints.
// Set WEBHOOK_BASE_URL to a publicly reachable URL (localtunnel, ngrok, etc.)
// so Google and Outlook can deliver push notifications to /v1/webhooks/*.
func webhookBaseURL() string {
	base := os.Getenv("WEBHOOK_BASE_URL")
	if base == "" {
		base = "http://localhost:8081"
	}
	return base
}

// SyncCalendarMailboxActivity performs the synchronization task for a single calendar.
// enqueuedAt is when the webhook notification entered the Kafka queue; if zero (e.g. full_sync
// or safety_polling), duration_ms measures only the activity execution time.
func (a *Activities) SyncCalendarMailboxActivity(ctx context.Context, calendarID string, syncType string, enqueuedAt time.Time) error {
	startTime := time.Now()
	if !enqueuedAt.IsZero() {
		startTime = enqueuedAt
	}
	log.Printf("[DEBUG] sync: START calendar=%s sync_type=%s", calendarID, syncType)

	// 1. Fetch Calendar & Integration Account Details
	var accountID, providerCalendarID, provider, email string
	var syncToken sql.NullString
	var syncDirection string
	var bootstrapped bool
	var encryptedCreds []byte
	var webhookExpiresAt sql.NullTime
	query := `
		SELECT c.account_id, c.provider_calendar_id, c.sync_token, c.sync_direction, c.bootstrapped,
		       a.provider, a.email, a.encrypted_credentials, c.webhook_expires_at
		FROM calendars c
		JOIN accounts a ON c.account_id = a.id
		WHERE c.id = $1
	`
	err := a.DB.QueryRowContext(ctx, query, calendarID).Scan(
		&accountID, &providerCalendarID, &syncToken, &syncDirection, &bootstrapped,
		&provider, &email, &encryptedCreds, &webhookExpiresAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			log.Printf("[WARN] sync: calendar=%s not found in DB (orphaned workflow)", calendarID)
			return cadence.NewCustomError(ErrCalendarNotFound)
		}
		log.Printf("[ERROR] sync: calendar=%s DB fetch failed: %v", calendarID, err)
		return fmt.Errorf("activity: failed to fetch calendar details: %w", err)
	}
	wasInitialSync := !syncToken.Valid || syncToken.String == ""
	log.Printf("[DEBUG] sync: calendar=%s provider=%s email=%s direction=%s bootstrapped=%v has_sync_token=%v initial=%v",
		calendarID, provider, email, syncDirection, bootstrapped, syncToken.Valid, wasInitialSync)

	// Proactive watch expiry guard: if the provider watch/subscription has
	// expired (or was never registered), re-register it before syncing so we
	// don't silently fall back to polling-only mode indefinitely.
	// This catches the case where WebhookRenewalWorkflow exhausted all retries
	// and gave up — the 6-hour safety timer would still fire syncs, but push
	// notifications would be dead until the next renewal attempt.
	if provider == "google" || provider == "outlook" {
		watchExpired := !webhookExpiresAt.Valid || webhookExpiresAt.Time.Before(time.Now())
		if watchExpired {
			log.Printf("[WARN] sync: calendar=%s watch subscription expired or missing (expires_at=%v) — re-registering proactively",
				calendarID, webhookExpiresAt.Time)
			if regErr := a.RegisterWebhookActivity(ctx, calendarID); regErr != nil {
				// Non-fatal: log and continue. The sync itself can still succeed
				// and the 6-hour safety timer keeps events flowing. The next
				// WebhookRenewalWorkflow iteration will retry registration.
				log.Printf("[WARN] sync: calendar=%s proactive watch re-registration failed (continuing with polling fallback): %v",
					calendarID, regErr)
			} else {
				log.Printf("[INFO] sync: calendar=%s proactive watch re-registration succeeded", calendarID)
			}
		}
	}

	// For the initial full sync (no sync token yet) bound the fetch to
	// now → now+2 years so we only cache upcoming events and avoid pulling
	// the user's entire calendar history. Incremental syncs (sync token present)
	// don't need these bounds — the token scopes the response to changes since
	// the last sync regardless of event time.
	var initialSyncTimeMin, initialSyncTimeMax string
	if wasInitialSync {
		now := time.Now().UTC()
		// Look back 30 days so events created before this calendar was connected
		// (or events that already ended today) are captured on the first sync.
		// The sync token issued at the end of this full scan will then track all
		// subsequent changes going forward, so the 30-day window only applies once.
		initialSyncTimeMin = now.AddDate(0, 0, -30).Format(time.RFC3339)
		initialSyncTimeMax = now.AddDate(2, 0, 0).Format(time.RFC3339)
	}

	// 2. Resolve Client ID / Client Secret overrides for Multi-Tenancy
	var tenantID sql.NullString
	_ = a.DB.QueryRowContext(ctx, "SELECT tenant_id FROM accounts WHERE id = $1", accountID).Scan(&tenantID)

	tenantIDStr := ""
	if tenantID.Valid {
		tenantIDStr = tenantID.String
	}

	creds, err := auth.ResolveOAuthCredentials(a.DB, a.RDB, tenantIDStr, provider, a.PlatformDefaults)
	if err != nil {
		return fmt.Errorf("activity: failed to resolve oauth credentials: %w", err)
	}

	refreshTokenBytes, err := auth.Decrypt(encryptedCreds, auth.MasterKeySeed)
	if err != nil {
		return fmt.Errorf("activity: failed to decrypt refresh token: %w", err)
	}
	refreshToken := string(refreshTokenBytes)

	// Enforce the tiered rate-limit budget before every outbound provider API
	// call. Cadence retries with backoff on quota errors.
	tier := ratelimit.TierIncrementalSync
	if wasInitialSync && !bootstrapped {
		tier = ratelimit.TierInitialSync
	}
	if err := ratelimit.CheckTieredProviderQuota(a.RDB, a.DB, provider, tenantIDStr, accountID, email, tier, bootstrapped); err != nil {
		log.Printf("[WARN] sync: calendar=%s rate-limit hit (tier=%s): %v", calendarID, tier, err)
		return fmt.Errorf("activity: provider quota exceeded, will retry: %w", err)
	}
	// Concurrent slot limiting applies only to initial (full) syncs, where jobs
	// are long-running and benefit from concurrency control. Incremental syncs
	// are fast (seconds each); the RPM check above is the correct throttle for
	// those — gating them on concurrency slots caps throughput far below the
	// configured RPM budget (e.g. 3 concurrent × 30/min per slot = 90/min << 600/min).
	if wasInitialSync && !bootstrapped {
		if err := waitForSyncSlot(ctx, a.RDB, a.DB, provider, tenantIDStr, email); err != nil {
			log.Printf("[WARN] sync: calendar=%s concurrent sync limit exceeded: %v", calendarID, err)
			return fmt.Errorf("activity: concurrent sync limit exceeded, will retry: %w", err)
		}
		defer ratelimit.ReleaseProviderSync(a.RDB, a.DB, provider, tenantIDStr, email)
	}
	log.Printf("[DEBUG] sync: calendar=%s rate-limit OK, starting provider sync (provider=%s)", calendarID, provider)

	var newSyncToken string
	eventsSynced := 0
	var syncErr error
	// syncedEntityIDs collects the provider_event_id for every event upserted in
	// this batch. Sent in the calendar.synced webhook so tenants can correlate
	// their records with the provider's entity identifiers without a second API call.
	syncedEntityIDs := make([]string, 0)

	// txStartedAt is captured just before the transaction so we can query
	// last_inbound_at >= txStartedAt after commit to find events that changed.
	// A 5-second buffer guards against minor Go↔DB clock drift.
	txStartedAt := time.Now().Add(-5 * time.Second)
	deletedEvents := make([]inboundChange, 0)

	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("activity: transaction begin failed: %w", err)
	}
	defer tx.Rollback()

	currentSyncToken := ""
	if syncToken.Valid {
		currentSyncToken = syncToken.String
	}

	switch provider {
	case "google":
		log.Printf("[DEBUG] sync: calendar=%s refreshing Google access token", calendarID)
		tokenResp, err := providers.RefreshGoogleAccessToken(ctx, creds.ClientID, creds.ClientSecret, refreshToken)
		if err != nil {
			log.Printf("[ERROR] sync: calendar=%s Google token refresh failed: %v", calendarID, err)
			errStr := err.Error()
			if strings.Contains(errStr, "invalid_grant") ||
				strings.Contains(errStr, "invalid_client") ||
				strings.Contains(errStr, "no access_token") {
				// Permanent credential failure — mark account invalid so the user
				// knows to reconnect, then stop retrying.
				_, _ = a.DB.ExecContext(ctx,
					`UPDATE accounts SET status = 'invalid_credentials', updated_at = NOW() WHERE id = $1`,
					accountID)
				return cadence.NewCustomError("GoogleAuthError",
					fmt.Sprintf("Google credentials are invalid for account %s: %v", accountID, err))
			}
			return fmt.Errorf("activity: failed to refresh access token: %w", err)
		}
		log.Printf("[DEBUG] sync: calendar=%s Google token refreshed OK (expires_in=%ds)", calendarID, tokenResp.ExpiresIn)
		// Update token expiry
		expiresAt := time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)
		_, _ = a.DB.ExecContext(ctx, "UPDATE accounts SET token_expires_at = $1 WHERE id = $2", expiresAt, accountID)

		client := providers.NewGoogleClient(tokenResp.AccessToken)
		pageToken := ""
		for {
			log.Printf("[DEBUG] sync: calendar=%s calling Google ListEvents sync_token=%v page_token=%q time_min=%q",
				calendarID, syncToken.Valid, pageToken, initialSyncTimeMin)
			resp, err := client.ListEvents(ctx, providerCalendarID, currentSyncToken, pageToken, initialSyncTimeMin, initialSyncTimeMax)
			if err != nil {
				// 401 from the Calendar API means the access token itself was rejected —
				// almost always a permanent credential problem (wrong client, revoked
				// token, Calendar API disabled). Mark the account and stop retrying.
				if strings.Contains(err.Error(), "[401]") {
					_, _ = a.DB.ExecContext(ctx,
						`UPDATE accounts SET status = 'invalid_credentials', updated_at = NOW() WHERE id = $1`,
						accountID)
					return cadence.NewCustomError("GoogleAuthError",
						fmt.Sprintf("Google Calendar API rejected the access token for account %s — "+
							"verify GOOGLE_CLIENT_ID/GOOGLE_CLIENT_SECRET and that the Calendar API is "+
							"enabled in your Google Cloud project. Re-connect the calendar to fix: %v",
							accountID, err))
				}
				if err.Error() == "google: invalid page token" {
					// Page token is stale (can happen when a sync takes longer than
					// Google's short page-token TTL, or after an activity retry).
					// Events from prior pages are already committed per-page, so there
					// is nothing to roll back. Reset the sync token so the next Cadence
					// retry starts a clean full re-fetch.
					log.Printf("[WARN] sync: calendar=%s Google invalid page token — resetting sync token for full resync", calendarID)
					_, _ = a.DB.ExecContext(ctx, "UPDATE calendars SET sync_token = NULL WHERE id = $1", calendarID)
					return fmt.Errorf("activity: google page token expired, sync token reset — Cadence will retry from full sync")
				}
				if err.Error() == "google: sync token expired (410 Gone)" {
					// Sync token expired (410): Google requires a full re-fetch.
					// DO NOT delete events upfront — that creates a visible empty-
					// calendar window while the full sync runs (can be minutes for
					// large calendars). Instead:
					//   1. Preserve pending_outbound events to dead_letters so they
					//      are not silently lost.
					//   2. Clear the sync token so the Cadence retry starts a fresh
					//      full sync.
					//   3. After the full sync completes, tombstone any events within
					//      the sync window that were NOT returned by Google — those
					//      were deleted on the provider side during the gap.
					// Preserve pending_outbound events to dead_letters before sync state is lost.
					// Use a.DB directly — no active event transaction to roll back here.
					_, _ = a.DB.ExecContext(ctx, `
						INSERT INTO dead_letters (calendar_id, tenant_id, provider, error_message, payload, status)
						SELECT e.calendar_id,
						       (SELECT a.tenant_id FROM accounts a JOIN calendars c ON c.account_id=a.id WHERE c.id=e.calendar_id LIMIT 1),
						       $2,
						       'sync token expired: pending_outbound event preserved before full resync',
						       jsonb_build_object('event_id', e.id, 'provider_event_id', e.provider_event_id,
						                          'title', e.title, 'calendar_id', e.calendar_id),
						       'pending'
						FROM events e
						WHERE e.calendar_id = $1 AND e.sync_state = 'pending_outbound'
					`, calendarID, provider)
					_, _ = a.DB.ExecContext(ctx, "UPDATE calendars SET sync_token = NULL WHERE id = $1", calendarID)
					return errors.New("activity: sync token expired, reset sync token — Cadence will retry from full sync")
				}
				syncErr = fmt.Errorf("activity: google list events failed: %w", err)
				break
			}
			if resp.NextSyncToken != "" {
				newSyncToken = resp.NextSyncToken
			}
			log.Printf("[DEBUG] sync: calendar=%s Google page returned %d items next_page=%v next_sync_token=%v",
				calendarID, len(resp.Items), resp.NextPageToken != "", resp.NextSyncToken != "")
			// Each page gets its own short transaction so that events from
			// completed pages survive a page-token expiry on a later page.
			pageTx, pageTxErr := a.DB.BeginTx(ctx, nil)
			if pageTxErr != nil {
				syncErr = fmt.Errorf("activity: google: begin page transaction failed: %w", pageTxErr)
				break
			}
			pageErr := false
			for _, item := range resp.Items {
				if item.Status == "cancelled" {
					var delID string
					if delErr := pageTx.QueryRowContext(ctx,
						"DELETE FROM events WHERE calendar_id = $1 AND provider_event_id = $2 RETURNING id",
						calendarID, item.ID,
					).Scan(&delID); delErr != nil && delErr != sql.ErrNoRows {
						syncErr = fmt.Errorf("activity: google: failed to delete event %s: %w", item.ID, delErr)
						pageErr = true
						break
					}
					if delID != "" {
						deletedEvents = append(deletedEvents, inboundChange{id: delID, providerEventID: item.ID, deleted: true})
					}
				} else {
					// Scenario 1: entity_id (provider event ID) must be present.
					// Without it we cannot reliably identify or time-bound the event,
					// so mark as conflict and skip start/end time population.
					if item.ID == "" {
						if _, err := pageTx.ExecContext(ctx, `
							INSERT INTO events (calendar_id, provider_event_id, title, start_time, end_time, status, sync_state)
							VALUES ($1, '', $2, 'epoch'::timestamp with time zone, 'epoch'::timestamp with time zone, 'confirmed', 'conflict')
							ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
								sync_state = 'conflict', updated_at = NOW()
						`, calendarID, item.Summary); err != nil {
							syncErr = fmt.Errorf("activity: google: failed to mark no-entity-id event as conflict: %w", err)
							pageErr = true
							break
						}
						eventsSynced++
						continue
					}
					// NEW-4 FIX: map Google status → local status.
					// Google statuses: "confirmed", "tentative", "cancelled".
					// "cancelled" is handled by the delete branch above, so only
					// "confirmed" and "tentative" reach here.
					localStatus := "confirmed"
					if item.Status == "tentative" {
						localStatus = "tentative"
					}
					start := item.Start.DateTime
					if start == "" {
						start = item.Start.Date + "T00:00:00Z"
					}
					end := item.End.DateTime
					if end == "" {
						end = item.End.Date + "T00:00:00Z"
					}
					transparency := item.Transparency
					if transparency == "" {
						transparency = "opaque"
					}
					// SYNC-1 FIX: parse all elements of recurrence[]; store RRULE separately from EXDATE/RDATE.
					var rrule, exdate *string
					for _, r := range item.Recurrence {
						if strings.HasPrefix(r, "RRULE:") {
							v := r
							rrule = &v
						} else if strings.HasPrefix(r, "EXDATE") || strings.HasPrefix(r, "RDATE") {
							if exdate == nil {
								exdate = &r
							} else {
								combined := *exdate + "\n" + r
								exdate = &combined
							}
						}
					}
					// GOOGLE-2 FIX: populate recurring_event_id from Google's recurringEventId field.
					var recurringEventID *string
					if item.RecurringEventID != "" {
						recurringEventID = &item.RecurringEventID
					}
					// TZ-1 FIX: detect all-day events.
					isAllDay := item.Start.DateTime == "" && item.Start.Date != ""
					var dateOnlyStart, dateOnlyEnd *string
					if isAllDay {
						s := item.Start.Date
						e2 := item.End.Date
						dateOnlyStart = &s
						dateOnlyEnd = &e2
					}
					// Extract organizer email and conference URL.
					var organizerEmail *string
					for _, a := range item.Attendees {
						if a.Organizer {
							email := strings.ToLower(a.Email)
							organizerEmail = &email
							break
						}
					}
					var conferenceURL *string
					if item.HangoutLink != "" {
						u := item.HangoutLink
						conferenceURL = &u
					}
					var color *string
					if item.ColorID != "" {
						c := item.ColorID
						color = &c
					}
					visibility := googleVisibilityStr(item.Visibility)
					canonHash := canonical.Hash(canonical.FromGoogleEvent(item))
					pendingState := inboundPendingState(syncDirection)
					log.Printf("[DEBUG] sync: google upsert event_id=%s title=%q start=%s is_all_day=%v pending_state=%s",
						item.ID, item.Summary, start, isAllDay, pendingState)
					if _, err := pageTx.ExecContext(ctx, `
						INSERT INTO events (calendar_id, provider_event_id, title, start_time, end_time, status, etag,
						                   transparency, recurrence_rule, exdate, recurring_event_id,
						                   is_all_day, date_only_start, date_only_end,
						                   organizer_email, conference_url, color, visibility,
						                   canonical_hash, last_inbound_hash, sync_state, last_inbound_at,
						                   provider_start_time, provider_end_time)
						VALUES ($1, $2, $3, $4::timestamp with time zone, $5::timestamp with time zone, $20, $6,
						        $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $18, $19, NOW(),
						        $4::timestamp with time zone, $5::timestamp with time zone)
						ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
							title               = EXCLUDED.title,
							status              = EXCLUDED.status,
							start_time          = EXCLUDED.start_time,
							end_time            = EXCLUDED.end_time,
							etag                = EXCLUDED.etag,
							transparency        = EXCLUDED.transparency,
							recurrence_rule     = EXCLUDED.recurrence_rule,
							exdate              = EXCLUDED.exdate,
							recurring_event_id  = EXCLUDED.recurring_event_id,
							is_all_day          = EXCLUDED.is_all_day,
							date_only_start     = EXCLUDED.date_only_start,
							date_only_end       = EXCLUDED.date_only_end,
							organizer_email     = EXCLUDED.organizer_email,
							conference_url      = EXCLUDED.conference_url,
							color               = EXCLUDED.color,
							visibility          = EXCLUDED.visibility,
							canonical_hash      = EXCLUDED.canonical_hash,
							last_inbound_hash   = EXCLUDED.last_inbound_hash,
							provider_start_time = EXCLUDED.start_time,
							provider_end_time   = EXCLUDED.end_time,
							last_inbound_at     = CASE WHEN EXCLUDED.canonical_hash != events.canonical_hash OR events.canonical_hash IS NULL OR events.last_inbound_at IS NULL
							                          THEN NOW() ELSE events.last_inbound_at END,
							sync_state          = CASE
							                         WHEN events.sync_state = 'conflict' THEN events.sync_state
							                         WHEN EXCLUDED.canonical_hash = events.last_outbound_hash AND events.last_outbound_hash IS NOT NULL THEN 'synced'
							                         WHEN EXCLUDED.canonical_hash != events.canonical_hash OR events.canonical_hash IS NULL THEN $19
							                         ELSE events.sync_state
							                     END,
							version_id          = events.version_id + 1,
							updated_at          = NOW()
						WHERE EXCLUDED.etag != events.etag OR events.etag IS NULL OR events.last_inbound_at IS NULL
					`, calendarID, item.ID, item.Summary, start, end, item.ETag, transparency,
						rrule, exdate, recurringEventID,
						isAllDay, dateOnlyStart, dateOnlyEnd,
						organizerEmail, conferenceURL, color, visibility,
						canonHash, pendingState, localStatus); err != nil {
						log.Printf("[ERROR] sync: google upsert FAILED event_id=%s: %v", item.ID, err)
						syncErr = fmt.Errorf("activity: google: failed to upsert event %s: %w", item.ID, err)
						pageErr = true
						break
					}
					// FUNC-1 FIX: sync attendees — delete existing then re-insert.
					_, _ = pageTx.ExecContext(ctx, `DELETE FROM attendees WHERE event_id = (SELECT id FROM events WHERE calendar_id=$1 AND provider_event_id=$2)`, calendarID, item.ID)
					for _, a := range item.Attendees {
						if a.Email == "" {
							continue
						}
						_, _ = pageTx.ExecContext(ctx, `
							INSERT INTO attendees (event_id, email, name, response_status, is_organizer)
							SELECT id, $2, $3, $4, $5 FROM events WHERE calendar_id=$1 AND provider_event_id=$6
							ON CONFLICT (event_id, email) DO UPDATE SET
								name=EXCLUDED.name, response_status=EXCLUDED.response_status, is_organizer=EXCLUDED.is_organizer
						`, calendarID, strings.ToLower(a.Email), a.DisplayName, a.ResponseStatus, a.Organizer, item.ID)
					}
					syncedEntityIDs = append(syncedEntityIDs, item.ID)
				}
				eventsSynced++
			}
			if pageErr {
				pageTx.Rollback()
				break
			}
			if commitErr := pageTx.Commit(); commitErr != nil {
				syncErr = fmt.Errorf("activity: google: page transaction commit failed: %w", commitErr)
				break
			}
			if resp.NextPageToken == "" {
				break
			}
			pageToken = resp.NextPageToken
		}

	case "outlook":
		tokenResp, err := providers.RefreshOutlookAccessToken(ctx, creds.ClientID, creds.ClientSecret, refreshToken, "common")
		if err != nil {
			msg := err.Error()
			if strings.Contains(msg, "invalid_scope") || strings.Contains(msg, "invalid_grant") {
				// Permanent auth failure — retrying will never succeed. The account
				// must re-authenticate. Return a non-wrapped sentinel so the workflow
				// scheduler does not keep requeueing this calendar.
				return fmt.Errorf("activity: outlook auth permanently invalid, account requires re-authentication: %w", err)
			}
			return fmt.Errorf("activity: failed to refresh access token: %w", err)
		}
		expiresAt := time.Now().Add(time.Duration(tokenResp.ExpiresIn) * time.Second)
		_, _ = a.DB.ExecContext(ctx, "UPDATE accounts SET token_expires_at = $1 WHERE id = $2", expiresAt, accountID)

		client := providers.NewOutlookClient(tokenResp.AccessToken)
		nextLink := currentSyncToken
		for {
			resp, err := client.ListEventsDelta(ctx, email, providerCalendarID, nextLink, initialSyncTimeMin, initialSyncTimeMax)
			if err != nil {
				if err.Error() == "outlook: delta token expired (ErrorInvalidDeltaToken)" {
					// SYNC-2 FIX: preserve pending_outbound events before wiping.
					_, _ = tx.ExecContext(ctx, `
						INSERT INTO dead_letters (calendar_id, tenant_id, provider, error_message, payload, status)
						SELECT e.calendar_id,
						       (SELECT a.tenant_id FROM accounts a JOIN calendars c ON c.account_id=a.id WHERE c.id=e.calendar_id LIMIT 1),
						       $2,
						       'delta token expired: pending_outbound event preserved before full resync',
						       jsonb_build_object('event_id', e.id, 'provider_event_id', e.provider_event_id,
						                          'title', e.title, 'calendar_id', e.calendar_id),
						       'pending'
						FROM events e
						WHERE e.calendar_id = $1 AND e.sync_state = 'pending_outbound'
					`, calendarID, provider)
					_, _ = tx.ExecContext(ctx, "DELETE FROM events WHERE calendar_id = $1", calendarID)
					_, _ = tx.ExecContext(ctx, "UPDATE calendars SET sync_token = NULL WHERE id = $1", calendarID)
					tx.Commit()
					return errors.New("activity: delta token expired, reset database state and trigger full sync retry")
				}
				syncErr = fmt.Errorf("activity: outlook delta failed: %w", err)
				break
			}
			if resp.ODataDeltaLink != "" {
				newSyncToken = resp.ODataDeltaLink
			}
			pageErr := false
			for _, item := range resp.Value {
				if item.ODataRemoved != nil || item.IsCancelled {
					var delID string
					if delErr := tx.QueryRowContext(ctx,
						"DELETE FROM events WHERE calendar_id = $1 AND provider_event_id = $2 RETURNING id",
						calendarID, item.ID,
					).Scan(&delID); delErr != nil && delErr != sql.ErrNoRows {
						syncErr = fmt.Errorf("activity: outlook: failed to delete event %s: %w", item.ID, delErr)
						pageErr = true
						break
					}
					if delID != "" {
						deletedEvents = append(deletedEvents, inboundChange{id: delID, providerEventID: item.ID, deleted: true})
					}
				} else {
					// Scenario 1: entity_id (provider event ID) must be present.
					if item.ID == "" {
						if _, err := tx.ExecContext(ctx, `
							INSERT INTO events (calendar_id, provider_event_id, title, start_time, end_time, status, sync_state)
							VALUES ($1, '', $2, 'epoch'::timestamp with time zone, 'epoch'::timestamp with time zone, 'confirmed', 'conflict')
							ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
								sync_state = 'conflict', updated_at = NOW()
						`, calendarID, item.Subject); err != nil {
							syncErr = fmt.Errorf("activity: outlook: failed to mark no-entity-id event as conflict: %w", err)
							pageErr = true
							break
						}
						eventsSynced++
						continue
					}
					transparency := "opaque"
					if item.ShowAs == "free" {
						transparency = "transparent"
					}
					// TZ-1 FIX: handle all-day events.
					isAllDay := item.IsAllDay
					var startStr, endStr string
					var dateOnlyStart, dateOnlyEnd *string
					if isAllDay && len(item.Start.DateTime) >= 10 {
						s := item.Start.DateTime[:10]
						e2 := item.End.DateTime[:10]
						dateOnlyStart = &s
						dateOnlyEnd = &e2
						startStr = item.Start.DateTime[:10] + "T00:00:00Z"
						endStr = item.End.DateTime[:10] + "T00:00:00Z"
					} else {
						startStr = item.Start.DateTime
						endStr = item.End.DateTime
					}
					// OUTLOOK-2 FIX: use full body content if available, fall back to preview.
					description := item.Body.Content
					if description == "" {
						description = item.BodyPreview
					}
					// Organizer and conference URL.
					var organizerEmail *string
					if item.Organizer.EmailAddress.Address != "" {
						email := strings.ToLower(item.Organizer.EmailAddress.Address)
						organizerEmail = &email
					}
					var conferenceURL *string
					if item.OnlineMeeting != nil && item.OnlineMeeting.JoinURL != "" {
						u := item.OnlineMeeting.JoinURL
						conferenceURL = &u
					}
					// GOOGLE-2 FIX: populate recurring_event_id from SeriesMasterID.
					var recurringEventID *string
					if item.SeriesMasterID != nil && *item.SeriesMasterID != "" {
						recurringEventID = item.SeriesMasterID
					}
					visibility := outlookVisibilityStr(item.Sensitivity)
					canonHash := canonical.Hash(canonical.FromOutlookEvent(item))
					pendingState := inboundPendingState(syncDirection)
					if _, err := tx.ExecContext(ctx, `
						INSERT INTO events (calendar_id, provider_event_id, title, description, start_time, end_time, status, etag,
						                   transparency, recurring_event_id, is_all_day, date_only_start, date_only_end,
						                   organizer_email, conference_url, visibility,
						                   canonical_hash, last_inbound_hash, sync_state, last_inbound_at,
						                   provider_start_time, provider_end_time)
						VALUES ($1, $2, $3, $4, $5::timestamp with time zone, $6::timestamp with time zone, 'confirmed', $7,
						        $8, $9, $10, $11, $12, $13, $14, $15, $16, $16, $17, NOW(),
						        $5::timestamp with time zone, $6::timestamp with time zone)
						ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
							title               = EXCLUDED.title,
							description         = EXCLUDED.description,
							start_time          = EXCLUDED.start_time,
							end_time            = EXCLUDED.end_time,
							etag                = EXCLUDED.etag,
							transparency        = EXCLUDED.transparency,
							recurring_event_id  = EXCLUDED.recurring_event_id,
							is_all_day          = EXCLUDED.is_all_day,
							date_only_start     = EXCLUDED.date_only_start,
							date_only_end       = EXCLUDED.date_only_end,
							organizer_email     = EXCLUDED.organizer_email,
							conference_url      = EXCLUDED.conference_url,
							visibility          = EXCLUDED.visibility,
							canonical_hash      = EXCLUDED.canonical_hash,
							last_inbound_hash   = EXCLUDED.last_inbound_hash,
							provider_start_time = EXCLUDED.start_time,
							provider_end_time   = EXCLUDED.end_time,
							last_inbound_at     = CASE WHEN EXCLUDED.canonical_hash != events.canonical_hash OR events.canonical_hash IS NULL OR events.last_inbound_at IS NULL
							                          THEN NOW() ELSE events.last_inbound_at END,
							sync_state          = CASE
							                         WHEN events.sync_state = 'conflict' THEN events.sync_state
							                         WHEN EXCLUDED.canonical_hash = events.last_outbound_hash AND events.last_outbound_hash IS NOT NULL THEN 'synced'
							                         WHEN EXCLUDED.canonical_hash != events.canonical_hash OR events.canonical_hash IS NULL THEN $17
							                         ELSE events.sync_state
							                     END,
							version_id          = events.version_id + 1,
							updated_at          = NOW()
						WHERE EXCLUDED.etag != events.etag OR events.etag IS NULL OR events.last_inbound_at IS NULL
					`, calendarID, item.ID, item.Subject, description, startStr, endStr, item.ChangeKey,
						transparency, recurringEventID, isAllDay, dateOnlyStart, dateOnlyEnd,
						organizerEmail, conferenceURL, visibility,
						canonHash, pendingState); err != nil {
						syncErr = fmt.Errorf("activity: outlook: failed to upsert event %s: %w", item.ID, err)
						pageErr = true
						break
					}
					// FUNC-1 FIX: sync attendees.
					_, _ = tx.ExecContext(ctx, `DELETE FROM attendees WHERE event_id = (SELECT id FROM events WHERE calendar_id=$1 AND provider_event_id=$2)`, calendarID, item.ID)
					for _, a := range item.Attendees {
						if a.EmailAddress.Address == "" {
							continue
						}
						_, _ = tx.ExecContext(ctx, `
							INSERT INTO attendees (event_id, email, name, response_status, is_organizer)
							SELECT id, $2, $3, $4, $5 FROM events WHERE calendar_id=$1 AND provider_event_id=$6
							ON CONFLICT (event_id, email) DO UPDATE SET
								name=EXCLUDED.name, response_status=EXCLUDED.response_status
						`, calendarID, strings.ToLower(a.EmailAddress.Address), a.EmailAddress.Name, a.Status.Response, false, item.ID)
					}
					syncedEntityIDs = append(syncedEntityIDs, item.ID)
				}
				eventsSynced++
			}
			if pageErr || resp.ODataNextLink == "" {
				break
			}
			nextLink = resp.ODataNextLink
		}

	case "caldav":
		syncErr = a.syncCalDAV(ctx, tx, calendarID, accountID, providerCalendarID, currentSyncToken, "", &newSyncToken, &eventsSynced, syncDirection, &syncedEntityIDs, &deletedEvents)

	case "ical":
		syncErr = a.syncICal(ctx, tx, calendarID, providerCalendarID, syncDirection, &eventsSynced, &syncedEntityIDs)

	default:
		return fmt.Errorf("activity: unsupported provider: %s", provider)
	}

	// Scenario 1: after all inbound events are processed, any event in this calendar
	// that still has no provider_event_id cannot be matched to a provider entity.
	// Mark those as conflict so tenants know they require manual resolution.
	if syncErr == nil {
		_, _ = tx.ExecContext(ctx, `
			UPDATE events
			SET sync_state = 'conflict', updated_at = NOW()
			WHERE calendar_id = $1
			  AND (provider_event_id IS NULL OR provider_event_id = '')
			  AND sync_state != 'conflict'
		`, calendarID)
	}

	if syncErr != nil {
		// 429 is a transient provider rate-limit — return immediately so Cadence
		// retries with exponential backoff. No DLQ write: this is not a real failure.
		// OUTLOOK-3 FIX: respect Retry-After header by sleeping the exact duration.
		if isProviderRateLimited(syncErr) {
			if wait := providers.ParseRetryAfterFromError(syncErr.Error()); wait > 0 {
				select {
				case <-ctx.Done():
				case <-time.After(wait):
				}
			}
			return fmt.Errorf("activity: provider rate limited, will retry: %w", syncErr)
		}
		// Write failed sync to DLQ
		_, _ = a.DB.ExecContext(ctx, `
			INSERT INTO dead_letters (calendar_id, tenant_id, provider, error_message, payload, status)
			VALUES ($1, (SELECT tenant_id FROM accounts WHERE id = $2), $3, $4, $5, 'pending')
		`, calendarID, accountID, provider, syncErr.Error(), fmt.Sprintf(`{"calendar_id":"%s","sync_type":"%s"}`, calendarID, syncType))
		duration := time.Since(startTime)
		_, _ = a.DB.ExecContext(ctx, `
			INSERT INTO sync_logs (calendar_id, sync_type, status, duration_ms, events_synced, error_message)
			VALUES ($1, $2, 'failed', $3, 0, $4)
		`, calendarID, syncType, duration.Milliseconds(), syncErr.Error())
		return syncErr
	}

	// Tombstone pass: after a successful full sync (wasInitialSync=true, which
	// also covers the 410 retry path), delete any events within the sync window
	// that Google did not return. These are events deleted on the provider side
	// while our sync token was expired. Events outside [timeMin, timeMax] are
	// historical records we never fetched and are left untouched.
	if wasInitialSync && len(syncedEntityIDs) > 0 && provider == "google" {
		// Build a placeholder list for the NOT IN clause.
		placeholders := make([]string, len(syncedEntityIDs))
		args := make([]interface{}, len(syncedEntityIDs)+3)
		args[0] = calendarID
		args[1] = initialSyncTimeMin
		args[2] = initialSyncTimeMax
		for i, id := range syncedEntityIDs {
			placeholders[i] = fmt.Sprintf("$%d", i+4)
			args[i+3] = id
		}
		tombstoneQuery := fmt.Sprintf(`
			DELETE FROM events
			WHERE calendar_id = $1
			  AND sync_state != 'pending_outbound'
			  AND start_time >= $2::timestamptz
			  AND start_time <= $3::timestamptz
			  AND provider_event_id NOT IN (%s)
		`, strings.Join(placeholders, ","))
		if res, err := tx.ExecContext(ctx, tombstoneQuery, args...); err == nil {
			if n, _ := res.RowsAffected(); n > 0 {
				log.Printf("[DEBUG] sync: calendar=%s tombstoned %d orphaned events after full resync", calendarID, n)
			}
		}
	}

	// Save new sync token; mark bootstrapped on first completed sync.
	setBootstrapped := wasInitialSync && !bootstrapped
	if newSyncToken != "" {
		_, err = tx.ExecContext(ctx,
			"UPDATE calendars SET sync_token = $1, last_synced_at = NOW(), bootstrapped = CASE WHEN $2 THEN TRUE ELSE bootstrapped END WHERE id = $3",
			newSyncToken, setBootstrapped, calendarID)
		if err != nil {
			return fmt.Errorf("activity: failed to save sync token: %w", err)
		}
	} else {
		_, _ = tx.ExecContext(ctx,
			"UPDATE calendars SET last_synced_at = NOW(), bootstrapped = CASE WHEN $1 THEN TRUE ELSE bootstrapped END WHERE id = $2",
			setBootstrapped, calendarID)
	}

	log.Printf("[DEBUG] sync: calendar=%s committing transaction events_synced=%d", calendarID, eventsSynced)
	if err := tx.Commit(); err != nil {
		log.Printf("[ERROR] sync: calendar=%s transaction commit failed: %v", calendarID, err)
		return fmt.Errorf("activity: transaction commit failed: %w", err)
	}
	log.Printf("[DEBUG] sync: calendar=%s transaction committed OK", calendarID)

	// Recompute conflict_count outside the transaction — this is a best-effort
	// denormalised counter; a slight lag is acceptable.
	var conflictCount int
	_ = a.DB.QueryRowContext(ctx,
		`UPDATE calendars SET conflict_count = (
			SELECT COUNT(*) FROM events WHERE calendar_id = $1 AND sync_state = 'conflict'
		) WHERE id = $1
		RETURNING conflict_count`,
		calendarID,
	).Scan(&conflictCount)

	var pendingInboundCount int
	_ = a.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM events WHERE calendar_id = $1 AND sync_state = 'pending_inbound'`,
		calendarID,
	).Scan(&pendingInboundCount)

	// Notify the tenant only if CalSync → Tenant direction is enabled.
	// syncDirection == "outbound" means tenant sends TO CalSync only; we don't push back.
	log.Printf("[DEBUG] sync: calendar=%s tenant=%q sync_direction=%s — deciding whether to dispatch per-event webhooks", calendarID, tenantIDStr, syncDirection)
	if syncDirection != models.SyncDirectionOutbound {
		log.Printf("[DEBUG] sync: calendar=%s dispatching calendar.synced webhook events_synced=%d pending_inbound=%d conflicts=%d",
			calendarID, eventsSynced, pendingInboundCount, conflictCount)
		go webhooks.CalendarSynced(a.DB, tenantIDStr, calendarID, syncType, eventsSynced, conflictCount, pendingInboundCount, syncedEntityIDs)

		// Per-event webhooks: fire event.inbound.deleted for events removed this sync.
		log.Printf("[DEBUG] sync: calendar=%s deleted_events=%d to dispatch", calendarID, len(deletedEvents))
		for _, ev := range deletedEvents {
			go webhooks.EventInboundChanged(a.DB, tenantIDStr, calendarID, ev.id, ev.providerEventID, "deleted", nil)
		}

		// Per-event webhooks: fire event.inbound.* for:
		//   1. Events that changed this sync (last_inbound_at >= txStartedAt)
		//   2. pending_inbound events that have never been notified (webhook_notified_at IS NULL)
		// webhook_notified_at is stamped before dispatching so repeat syncs with no
		// new changes don't re-send the same notifications.
		toNotifyRows, toNotifyErr := a.DB.QueryContext(ctx,
			`SELECT id, provider_event_id, sync_state,
			        (created_at >= $2) AS is_new
			 FROM events
			 WHERE calendar_id = $1
			   AND (
			         last_inbound_at >= $2
			         OR (sync_state = $3 AND webhook_notified_at IS NULL)
			       )`,
			calendarID, txStartedAt, models.SyncStatePendingInbound,
		)
		if toNotifyErr != nil {
			log.Printf("[ERROR] sync: calendar=%s failed to query events for webhook dispatch: %v", calendarID, toNotifyErr)
		} else {
			var toNotify []struct{ id, pid, ss, op string }
			for toNotifyRows.Next() {
				var eid, pid, ss string
				var isNew bool
				if toNotifyRows.Scan(&eid, &pid, &ss, &isNew) != nil {
					continue
				}
				op := "updated"
				if isNew {
					op = "created"
				}
				toNotify = append(toNotify, struct{ id, pid, ss, op string }{eid, pid, ss, op})
			}
			toNotifyRows.Close()

			if len(toNotify) > 0 {
				// Stamp webhook_notified_at on all matched events before dispatching so
				// that even if the goroutines are slow the next sync won't re-send them.
				ids := make([]string, len(toNotify))
				for i, e := range toNotify {
					ids[i] = e.id
				}
				_, _ = a.DB.ExecContext(ctx,
					`UPDATE events SET webhook_notified_at = NOW()
					 WHERE id = ANY($1::uuid[])`,
					"{"+strings.Join(ids, ",")+"}")

				for _, e := range toNotify {
					log.Printf("[DEBUG] sync: calendar=%s firing EventInboundChanged(%s) event=%s provider_event=%s sync_state=%s", calendarID, e.op, e.id, e.pid, e.ss)
					go webhooks.EventInboundChanged(a.DB, tenantIDStr, calendarID, e.id, e.pid, e.op, nil)
					if e.ss == string(models.SyncStatePendingInbound) {
						log.Printf("[DEBUG] sync: calendar=%s firing EventInboundPendingAck event=%s provider_event=%s", calendarID, e.id, e.pid)
						go webhooks.EventInboundPendingAck(a.DB, tenantIDStr, calendarID, e.id, e.pid)
					}
				}
				log.Printf("[DEBUG] sync: calendar=%s webhook dispatch total=%d", calendarID, len(toNotify))
			} else {
				log.Printf("[DEBUG] sync: calendar=%s no events to dispatch (all already notified and unchanged)", calendarID)
			}
		}
	} else {
		log.Printf("[DEBUG] sync: calendar=%s skipping tenant webhook (sync_direction=outbound)", calendarID)
	}

	duration := time.Since(startTime)
	log.Printf("[DEBUG] sync: DONE calendar=%s sync_type=%s events_synced=%d duration=%dms",
		calendarID, syncType, eventsSynced, duration.Milliseconds())
	_, _ = a.DB.ExecContext(ctx, `
		INSERT INTO sync_logs (calendar_id, sync_type, status, duration_ms, events_synced)
		VALUES ($1, $2, 'success', $3, $4)
	`, calendarID, syncType, duration.Milliseconds(), eventsSynced)

	return nil
}

// syncCalDAV performs incremental sync for a CalDAV calendar.
func (a *Activities) syncCalDAV(ctx context.Context, tx *sql.Tx, calendarID, accountID, serverURL, syncToken, _ string, newSyncToken *string, eventsSynced *int, syncDirection string, syncedEntityIDs *[]string, deletedEvents *[]inboundChange) error {
	// Fetch CalDAV credentials (username = email, app-specific password stored as encrypted_credentials)
	var email string
	var encryptedCreds []byte
	if err := a.DB.QueryRowContext(ctx, "SELECT email, encrypted_credentials FROM accounts WHERE id = $1", accountID).Scan(&email, &encryptedCreds); err != nil {
		return fmt.Errorf("activity: caldav: failed to fetch account: %w", err)
	}
	appPassword, err := auth.Decrypt(encryptedCreds, auth.MasterKeySeed)
	if err != nil {
		return fmt.Errorf("activity: caldav: failed to decrypt password: %w", err)
	}

	client := providers.NewCalDAVClient(serverURL, email, string(appPassword))
	result, err := client.SyncCollection(ctx, serverURL, syncToken)
	if err != nil {
		// CALDAV-2 FIX: 412 Precondition Failed means the sync token expired (Fastmail, Baikal).
		// Trigger a full resync the same way we handle 403/404.
		if strings.Contains(err.Error(), "(412)") {
			// Reset sync token so next run does a full sync.
			_, _ = tx.ExecContext(ctx, "UPDATE calendars SET sync_token = NULL WHERE id = $1", calendarID)
			return fmt.Errorf("activity: caldav sync token expired (412), reset for full resync: %w", err)
		}
		return fmt.Errorf("activity: caldav sync failed: %w", err)
	}

	*newSyncToken = result.NewSyncToken
	for _, item := range result.Changed {
		if item.Deleted {
			uid := hrefToUID(item.Href)
			var delID string
			if delErr := tx.QueryRowContext(ctx,
				"DELETE FROM events WHERE calendar_id = $1 AND provider_event_id = $2 RETURNING id",
				calendarID, uid,
			).Scan(&delID); delErr != nil && delErr != sql.ErrNoRows {
				return fmt.Errorf("activity: caldav: failed to delete event %s: %w", uid, delErr)
			}
			if delID != "" {
				*deletedEvents = append(*deletedEvents, inboundChange{id: delID, providerEventID: uid, deleted: true})
			}
		} else {
			icsData := item.ICS
			if icsData == "" {
				icsData, item.ETag, _ = client.GetCalendarObject(ctx, item.Href)
			}
			ev := providers.ParseICSEvent(icsData)
			if ev != nil {
				// Scenario 1: skip start/end population and mark conflict if no entity_id.
				if ev.UID == "" {
					_, _ = tx.ExecContext(ctx, `
						UPDATE events SET sync_state = 'conflict', updated_at = NOW()
						WHERE calendar_id = $1 AND (provider_event_id IS NULL OR provider_event_id = '')
					`, calendarID)
					*eventsSynced++
					continue
				}
				// TZ-1 FIX: detect all-day events.
				var dateOnlyStart, dateOnlyEnd *string
				var startStr, endStr string
				if ev.IsAllDay {
					s := ev.Start.Format("2006-01-02")
					e2 := ev.End.Format("2006-01-02")
					dateOnlyStart = &s
					dateOnlyEnd = &e2
					startStr = ev.Start.Format("2006-01-02") + "T00:00:00Z"
					endStr = ev.End.Format("2006-01-02") + "T00:00:00Z"
				} else {
					startStr = ev.Start.UTC().Format(time.RFC3339)
					endStr = ev.End.UTC().Format(time.RFC3339)
				}
				// SYNC-1 FIX: preserve exdate.
				var exdate *string
				if ev.Exdate != "" {
					exdate = &ev.Exdate
				}
				canonHash := canonical.Hash(canonical.FromICalEvent(*ev))
				if _, err := tx.ExecContext(ctx, `
					INSERT INTO events (calendar_id, provider_event_id, title, start_time, end_time, status, etag,
					                   is_all_day, date_only_start, date_only_end, exdate,
					                   canonical_hash, last_inbound_hash, sync_state, last_inbound_at,
					                   provider_start_time, provider_end_time)
					VALUES ($1, $2, $3, $4::timestamp with time zone, $5::timestamp with time zone, 'confirmed', $6,
					        $7, $8, $9, $10, $11, $11, $12, NOW(),
					        $4::timestamp with time zone, $5::timestamp with time zone)
					ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
						title               = EXCLUDED.title,
						start_time          = EXCLUDED.start_time,
						end_time            = EXCLUDED.end_time,
						etag                = EXCLUDED.etag,
						is_all_day          = EXCLUDED.is_all_day,
						date_only_start     = EXCLUDED.date_only_start,
						date_only_end       = EXCLUDED.date_only_end,
						exdate              = EXCLUDED.exdate,
						canonical_hash      = EXCLUDED.canonical_hash,
						last_inbound_hash   = EXCLUDED.last_inbound_hash,
						provider_start_time = EXCLUDED.start_time,
						provider_end_time   = EXCLUDED.end_time,
						last_inbound_at     = CASE WHEN EXCLUDED.canonical_hash != events.canonical_hash OR events.canonical_hash IS NULL OR events.last_inbound_at IS NULL
						                         THEN NOW() ELSE events.last_inbound_at END,
						sync_state          = CASE
						                        WHEN events.sync_state = 'conflict' THEN events.sync_state
						                        WHEN EXCLUDED.canonical_hash = events.last_outbound_hash AND events.last_outbound_hash IS NOT NULL THEN 'synced'
						                        WHEN EXCLUDED.canonical_hash != events.canonical_hash OR events.canonical_hash IS NULL THEN $12
						                        ELSE events.sync_state
						                    END,
						version_id          = events.version_id + 1,
						updated_at          = NOW()
					WHERE EXCLUDED.etag != events.etag OR events.etag IS NULL OR events.last_inbound_at IS NULL
				`, calendarID, ev.UID, ev.Summary,
					startStr, endStr, item.ETag,
					ev.IsAllDay, dateOnlyStart, dateOnlyEnd, exdate,
					canonHash, inboundPendingState(syncDirection)); err != nil {
					return fmt.Errorf("activity: caldav: failed to upsert event %s: %w", ev.UID, err)
				}
				*syncedEntityIDs = append(*syncedEntityIDs, ev.UID)
				*eventsSynced++
			}
		}
	}
	return nil
}

// hrefToUID extracts a fallback UID from a CalDAV resource href.
// CALDAV-3 FIX: prefer VCALENDAR:UID from parsed ICS body; use this only for deletes.
func hrefToUID(href string) string {
	parts := strings.Split(strings.TrimRight(href, "/"), "/")
	name := parts[len(parts)-1]
	if idx := strings.LastIndex(name, "."); idx > 0 {
		return name[:idx]
	}
	return name
}

// syncICal performs polling sync for a read-only iCal (.ics) feed.
func (a *Activities) syncICal(ctx context.Context, tx *sql.Tx, calendarID, feedURL, syncDirection string, eventsSynced *int, syncedEntityIDs *[]string) error {
	// Fetch stored ETag / Last-Modified for conditional GET
	var storedETag, storedLastModified sql.NullString
	_ = a.DB.QueryRowContext(ctx, "SELECT webhook_channel_id, webhook_resource_id FROM calendars WHERE id = $1", calendarID).Scan(&storedETag, &storedLastModified)

	client := providers.NewICalClient(feedURL)
	result, err := client.FetchFeed(ctx, storedETag.String, storedLastModified.String)
	if err != nil {
		return fmt.Errorf("activity: ical fetch failed: %w", err)
	}

	if result.NotModified {
		return nil
	}

	// Store updated ETag / Last-Modified in the webhook_channel_id / webhook_resource_id columns
	_, _ = tx.ExecContext(ctx, `
		UPDATE calendars SET webhook_channel_id = $1, webhook_resource_id = $2 WHERE id = $3
	`, result.ETag, result.LastModified, calendarID)

	// Get existing event UIDs for deletion detection
	existingUIDs := map[string]bool{}
	rows, _ := a.DB.QueryContext(ctx, "SELECT provider_event_id FROM events WHERE calendar_id = $1", calendarID)
	if rows != nil {
		for rows.Next() {
			var uid string
			if rows.Scan(&uid) == nil {
				existingUIDs[uid] = true
			}
		}
		rows.Close()
	}

	seenUIDs := map[string]bool{}
	for _, ev := range result.Events {
		// Scenario 1: skip start/end population and mark conflict if no entity_id.
		if ev.UID == "" {
			_, _ = tx.ExecContext(ctx, `
				UPDATE events SET sync_state = 'conflict', updated_at = NOW()
				WHERE calendar_id = $1 AND (provider_event_id IS NULL OR provider_event_id = '')
			`, calendarID)
			*eventsSynced++
			continue
		}
		seenUIDs[ev.UID] = true
		canonHash := canonical.Hash(canonical.FromICalEvent(ev))
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO events (calendar_id, provider_event_id, title, start_time, end_time, status,
			                   canonical_hash, last_inbound_hash, sync_state, last_inbound_at,
			                   provider_start_time, provider_end_time)
			VALUES ($1, $2, $3, $4::timestamp with time zone, $5::timestamp with time zone, 'confirmed',
			        $6, $6, $7, NOW(),
			        $4::timestamp with time zone, $5::timestamp with time zone)
			ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
				title               = EXCLUDED.title,
				start_time          = EXCLUDED.start_time,
				end_time            = EXCLUDED.end_time,
				canonical_hash      = EXCLUDED.canonical_hash,
				last_inbound_hash   = EXCLUDED.last_inbound_hash,
				provider_start_time = EXCLUDED.start_time,
				provider_end_time   = EXCLUDED.end_time,
				last_inbound_at     = CASE WHEN EXCLUDED.canonical_hash != events.canonical_hash OR events.canonical_hash IS NULL OR events.last_inbound_at IS NULL
				                         THEN NOW() ELSE events.last_inbound_at END,
				sync_state          = CASE
				                        WHEN events.sync_state = 'conflict' THEN events.sync_state
				                        WHEN EXCLUDED.canonical_hash = events.last_outbound_hash AND events.last_outbound_hash IS NOT NULL THEN 'synced'
				                        WHEN EXCLUDED.canonical_hash != events.canonical_hash OR events.canonical_hash IS NULL THEN $7
				                        ELSE events.sync_state
				                    END,
				version_id          = events.version_id + 1,
				updated_at          = NOW()
		`, calendarID, ev.UID, ev.Summary,
			ev.Start.UTC().Format(time.RFC3339), ev.End.UTC().Format(time.RFC3339),
			canonHash, inboundPendingState(syncDirection)); err != nil {
			return fmt.Errorf("activity: ical: failed to upsert event %s: %w", ev.UID, err)
		}
		*syncedEntityIDs = append(*syncedEntityIDs, ev.UID)
		*eventsSynced++
	}

	// Mark missing events as cancelled
	for uid := range existingUIDs {
		if !seenUIDs[uid] {
			_, _ = tx.ExecContext(ctx, "UPDATE events SET status = 'cancelled', updated_at = NOW() WHERE calendar_id = $1 AND provider_event_id = $2", calendarID, uid)
		}
	}
	return nil
}

// inboundPendingState returns the sync_state to assign to an event whose canonical
// hash changed on inbound. For outbound-only calendars the cache is still kept
// current (synced) — sync_direction only controls whether the tenant is notified,
// not whether the local cache is maintained.
func inboundPendingState(syncDirection string) string {
	if syncDirection == models.SyncDirectionOutbound {
		return models.SyncStateSynced
	}
	return models.SyncStatePendingInbound
}

// isProviderRateLimited returns true when the error is a transient provider
// quota or abuse signal. Both should be retried by Cadence (not written to
// DLQ) — abuse in particular must NOT be retried immediately at the HTTP
// level (it deepens the cooldown), so we return early from ListEvents with
// a "google: abuse detected" sentinel and let Cadence's backoff handle it.
func isProviderRateLimited(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "[429]") ||
		strings.Contains(msg, "google: abuse detected") ||
		(strings.Contains(msg, "[403]") &&
			(strings.Contains(msg, "userRateLimitExceeded") ||
				strings.Contains(msg, "rateLimitExceeded") ||
				strings.Contains(msg, "quota")))
}

// outlookVisibilityStr converts Outlook sensitivity to our canonical visibility.
func outlookVisibilityStr(s string) string {
	switch strings.ToLower(s) {
	case "private", "personal":
		return "private"
	case "confidential":
		return "confidential"
	default:
		return "default"
	}
}

// googleVisibilityStr converts a Google visibility string to our canonical form.
func googleVisibilityStr(v string) string {
	switch v {
	case "public":
		return "public"
	case "private":
		return "private"
	case "confidential":
		return "confidential"
	default:
		return "default"
	}
}

// RegisterWebhookActivity registers a webhook watch with the provider for a given calendar.
func (a *Activities) RegisterWebhookActivity(ctx context.Context, calendarID string) error {
	var accountID, providerCalendarID, provider, email string
	var encryptedCreds []byte
	err := a.DB.QueryRowContext(ctx, `
		SELECT c.account_id, c.provider_calendar_id, a.provider, a.email, a.encrypted_credentials
		FROM calendars c
		JOIN accounts a ON c.account_id = a.id
		WHERE c.id = $1
	`, calendarID).Scan(&accountID, &providerCalendarID, &provider, &email, &encryptedCreds)
	if err != nil {
		return fmt.Errorf("activity: register webhook: failed to fetch calendar: %w", err)
	}

	var tenantID sql.NullString
	_ = a.DB.QueryRowContext(ctx, "SELECT tenant_id FROM accounts WHERE id = $1", accountID).Scan(&tenantID)
	tenantIDStr := ""
	if tenantID.Valid {
		tenantIDStr = tenantID.String
	}

	creds, err := auth.ResolveOAuthCredentials(a.DB, a.RDB, tenantIDStr, provider, a.PlatformDefaults)
	if err != nil {
		return fmt.Errorf("activity: register webhook: failed to resolve credentials: %w", err)
	}

	refreshTokenBytes, err := auth.Decrypt(encryptedCreds, auth.MasterKeySeed)
	if err != nil {
		return fmt.Errorf("activity: register webhook: failed to decrypt token: %w", err)
	}

	watchURL := webhookBaseURL()
	log.Printf("[DEBUG] register-webhook: calendar=%s provider=%s webhook_base_url=%q", calendarID, provider, watchURL)

	activity.RecordHeartbeat(ctx, "resolving-token")
	switch provider {
	case "google":
		tokenResp, err := providers.RefreshGoogleAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes))
		if err != nil {
			log.Printf("[ERROR] register-webhook: calendar=%s google token refresh failed: %v", calendarID, err)
			return fmt.Errorf("activity: register webhook: google token refresh failed: %w", err)
		}
		log.Printf("[DEBUG] register-webhook: calendar=%s google token OK", calendarID)
		client := providers.NewGoogleClient(tokenResp.AccessToken)

		// Stop any existing channel before registering a new one so we don't
		// accumulate orphaned watches against the project quota.
		var oldChannelID, oldResourceID sql.NullString
		_ = a.DB.QueryRowContext(ctx,
			`SELECT webhook_channel_id, webhook_resource_id FROM calendars WHERE id = $1`, calendarID,
		).Scan(&oldChannelID, &oldResourceID)
		if oldChannelID.Valid && oldChannelID.String != "" {
			log.Printf("[DEBUG] register-webhook: calendar=%s stopping old watch channel=%s", calendarID, oldChannelID.String)
			if stopErr := client.StopWatchChannel(ctx, oldChannelID.String, oldResourceID.String); stopErr != nil {
				log.Printf("[WARN] register-webhook: calendar=%s stop old channel failed (continuing): %v", calendarID, stopErr)
			}
		}

		// Generate a channel token for HMAC verification
		tokenBytes := make([]byte, 16)
		_, _ = rand.Read(tokenBytes)
		channelToken := hex.EncodeToString(tokenBytes)

		fullWatchURL := watchURL + "/v1/webhooks/google"
		channelID := googleChannelID(providerCalendarID)
		log.Printf("[DEBUG] register-webhook: calendar=%s calling events.watch url=%s channel=%s", calendarID, fullWatchURL, channelID)
		activity.RecordHeartbeat(ctx, "calling-provider")
		watchResp, err := client.WatchCalendar(ctx, providerCalendarID, channelID, fullWatchURL, channelToken)
		if err != nil {
			log.Printf("[ERROR] register-webhook: calendar=%s google events.watch FAILED: %v", calendarID, err)
			return fmt.Errorf("activity: register webhook: google watch failed: %w", err)
		}
		log.Printf("[DEBUG] register-webhook: calendar=%s google watch registered channel_id=%s resource_id=%s",
			calendarID, watchResp.ID, watchResp.ResourceID)

		// Parse expiration (Google returns milliseconds epoch as string)
		expiresAt := time.Now().Add(7 * 24 * time.Hour)

		_, err = a.DB.ExecContext(ctx, `
			UPDATE calendars SET
				webhook_channel_id = $1,
				webhook_resource_id = $2,
				webhook_expires_at = $3,
				webhook_channel_token = $4,
				updated_at = NOW()
			WHERE id = $5
		`, watchResp.ID, watchResp.ResourceID, expiresAt, channelToken, calendarID)
		if err != nil {
			log.Printf("[ERROR] register-webhook: calendar=%s failed to save watch to DB: %v", calendarID, err)
			return fmt.Errorf("activity: register webhook: failed to save google watch: %w", err)
		}
		log.Printf("[DEBUG] register-webhook: calendar=%s watch saved to DB expires=%s", calendarID, expiresAt.Format(time.RFC3339))

	case "outlook":
		// Outlook subscription registration requires Microsoft Graph to perform a
		// live validation POST to the notification URL. Fail early and clearly if
		// WEBHOOK_BASE_URL is still the localhost default — Microsoft's servers
		// cannot reach a private address and the Graph API will return a
		// ValidationError, burning retries for no reason.
		base := webhookBaseURL()
		if strings.Contains(base, "localhost") || strings.Contains(base, "127.0.0.1") {
			return fmt.Errorf(
				"activity: register webhook: WEBHOOK_BASE_URL is %q which is not publicly accessible. "+
					"Set WEBHOOK_BASE_URL to a tunnel URL (e.g. ngrok, localtunnel) so Microsoft Graph "+
					"can reach the notification endpoint during subscription validation",
				base,
			)
		}

		tokenResp, err := providers.RefreshOutlookAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes), "common")
		if err != nil {
			return fmt.Errorf("activity: register webhook: outlook token refresh failed: %w", err)
		}
		client := providers.NewOutlookClient(tokenResp.AccessToken)

		// Generate a client state token for notification verification
		stateBytes := make([]byte, 16)
		_, _ = rand.Read(stateBytes)
		clientState := hex.EncodeToString(stateBytes)

		notificationURL := base + "/v1/webhooks/outlook"
		// Outlook max subscription is ~3 days
		expiresAt := time.Now().Add(2 * 24 * time.Hour)
		activity.RecordHeartbeat(ctx, "calling-provider")
		sub, err := client.CreateSubscription(ctx, email, providerCalendarID, notificationURL, clientState, expiresAt)
		if err != nil {
			return fmt.Errorf("activity: register webhook: outlook subscription failed: %w", err)
		}

		_, err = a.DB.ExecContext(ctx, `
			UPDATE calendars SET
				subscription_id = $1,
				webhook_channel_token = $2,
				webhook_expires_at = $3,
				updated_at = NOW()
			WHERE id = $4
		`, sub.ID, clientState, expiresAt, calendarID)
		if err != nil {
			return fmt.Errorf("activity: register webhook: failed to save outlook subscription: %w", err)
		}

	default:
		// CalDAV and iCal don't support webhooks; polling is handled by the safety timer
		return nil
	}

	return nil
}

// RenewWebhookWatchActivity renews the webhook subscription watches on the provider.
// Returns (true, nil) when the watch was unexpectedly revoked and a full re-registration
// was performed — the caller (WebhookRenewalWorkflow) should signal the sync workflow
// to trigger a full resync so missed events are caught.
func (a *Activities) RenewWebhookWatchActivity(ctx context.Context, calendarID string) (bool, error) {
	var accountID, providerCalendarID, provider, email string
	var channelID, resourceID, subscriptionID, channelToken sql.NullString
	var encryptedCreds []byte

	err := a.DB.QueryRowContext(ctx, `
		SELECT c.account_id, c.provider_calendar_id, a.provider, a.email, a.encrypted_credentials,
		       c.webhook_channel_id, c.webhook_resource_id, c.subscription_id, c.webhook_channel_token
		FROM calendars c
		JOIN accounts a ON c.account_id = a.id
		WHERE c.id = $1
	`, calendarID).Scan(&accountID, &providerCalendarID, &provider, &email, &encryptedCreds,
		&channelID, &resourceID, &subscriptionID, &channelToken)
	if err != nil {
		return false, fmt.Errorf("activity: renew webhook: failed to fetch calendar: %w", err)
	}

	var tenantID sql.NullString
	_ = a.DB.QueryRowContext(ctx, "SELECT tenant_id FROM accounts WHERE id = $1", accountID).Scan(&tenantID)
	tenantIDStr := ""
	if tenantID.Valid {
		tenantIDStr = tenantID.String
	}

	creds, err := auth.ResolveOAuthCredentials(a.DB, a.RDB, tenantIDStr, provider, a.PlatformDefaults)
	if err != nil {
		return false, fmt.Errorf("activity: renew webhook: failed to resolve credentials: %w", err)
	}

	refreshTokenBytes, err := auth.Decrypt(encryptedCreds, auth.MasterKeySeed)
	if err != nil {
		return false, fmt.Errorf("activity: renew webhook: failed to decrypt token: %w", err)
	}

	switch provider {
	case "google":
		// Google has no renewal API — always stop the old channel and create a new one.
		// Use providerCalendarID as channelID so the ingress can look it up by webhook_channel_id.
		tokenResp, err := providers.RefreshGoogleAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes))
		if err != nil {
			return false, fmt.Errorf("activity: renew webhook: google token refresh failed: %w", err)
		}
		client := providers.NewGoogleClient(tokenResp.AccessToken)

		// Detect unexpected revocation: if there is no stored channel the watch was
		// either never registered or was revoked outside the normal renewal cycle.
		wasRevoked := !channelID.Valid || channelID.String == ""

		if channelID.Valid && channelID.String != "" {
			_ = client.StopWatchChannel(ctx, channelID.String, resourceID.String)
		}

		tokenBuf := make([]byte, 16)
		_, _ = rand.Read(tokenBuf)
		newChannelToken := hex.EncodeToString(tokenBuf)
		watchURL := webhookBaseURL() + "/v1/webhooks/google"
		newChannelID := googleChannelID(providerCalendarID)
		watchResp, err := client.WatchCalendar(ctx, providerCalendarID, newChannelID, watchURL, newChannelToken)
		if err != nil {
			return wasRevoked, fmt.Errorf("activity: renew webhook: google re-watch failed: %w", err)
		}
		expiresAt := time.Now().Add(7 * 24 * time.Hour)
		_, _ = a.DB.ExecContext(ctx, `
			UPDATE calendars SET
				webhook_channel_id = $1,
				webhook_resource_id = $2,
				webhook_expires_at = $3,
				webhook_channel_token = $4,
				updated_at = NOW()
			WHERE id = $5
		`, watchResp.ID, watchResp.ResourceID, expiresAt, newChannelToken, calendarID)
		log.Printf("[DEBUG] renew-webhook: calendar=%s google re-watch done revoked=%v", calendarID, wasRevoked)
		return wasRevoked, nil

	case "outlook":
		if !subscriptionID.Valid {
			// No subscription stored — subscription was revoked or never created.
			log.Printf("[DEBUG] renew-webhook: calendar=%s outlook no subscription — re-registering (revoked)", calendarID)
			return true, a.RegisterWebhookActivity(ctx, calendarID)
		}
		tokenResp, err := providers.RefreshOutlookAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes), "common")
		if err != nil {
			return false, fmt.Errorf("activity: renew webhook: outlook token refresh failed: %w", err)
		}
		client := providers.NewOutlookClient(tokenResp.AccessToken)
		newExpiration := time.Now().Add(2 * 24 * time.Hour)
		if err := client.RenewSubscription(ctx, subscriptionID.String, newExpiration); err != nil {
			// Subscription expired or revoked — re-register and signal a full resync.
			log.Printf("[DEBUG] renew-webhook: calendar=%s outlook renew failed (%v) — re-registering (revoked)", calendarID, err)
			return true, a.RegisterWebhookActivity(ctx, calendarID)
		}
		_, _ = a.DB.ExecContext(ctx, `
			UPDATE calendars SET webhook_expires_at = $1, updated_at = NOW() WHERE id = $2
		`, newExpiration, calendarID)
	}

	return false, nil
}

// HandleWatchRevocationActivity is called when a watch subscription was revoked
// unexpectedly (detected by the renewal workflow or the ingress). It:
//  1. Clears the sync token so the next SyncCalendarMailboxActivity performs a
//     full resync and catches any events missed while the watch was inactive.
//  2. Resets webhook_notified_at on all pending_inbound events so they are
//     re-dispatched to the tenant during the next sync.
//  3. Re-registers the webhook watch with the provider.
func (a *Activities) HandleWatchRevocationActivity(ctx context.Context, calendarID string) error {
	log.Printf("[INFO] handle-watch-revocation: calendar=%s clearing sync token and re-registering watch", calendarID)

	// Clear sync token → forces full resync on next sync activity call.
	// Also reset bootstrapped so the time-window guard re-applies.
	if _, err := a.DB.ExecContext(ctx,
		`UPDATE calendars SET sync_token = NULL, bootstrapped = FALSE, updated_at = NOW() WHERE id = $1`,
		calendarID,
	); err != nil {
		return fmt.Errorf("handle watch revocation: clear sync token: %w", err)
	}

	// Reset webhook_notified_at for pending_inbound events so the next sync
	// re-dispatches them to the tenant's configured webhooks.
	_, _ = a.DB.ExecContext(ctx,
		`UPDATE events SET webhook_notified_at = NULL
		 WHERE calendar_id = $1 AND sync_state = 'pending_inbound'`,
		calendarID,
	)

	// Re-register the webhook watch with the provider.
	return a.RegisterWebhookActivity(ctx, calendarID)
}

// DeregisterWebhookActivity stops the provider watch/subscription for a calendar and
// clears the webhook columns in the DB. Best-effort: returns nil if the calendar row
// is already gone so the workflow can exit cleanly regardless.
func (a *Activities) DeregisterWebhookActivity(ctx context.Context, calendarID string) error {
	var provider string
	var accountID string
	var channelID, resourceID, subscriptionID sql.NullString
	var encryptedCreds []byte
	var tenantID sql.NullString

	err := a.DB.QueryRowContext(ctx, `
		SELECT a.provider, a.id, a.encrypted_credentials, a.tenant_id,
		       c.webhook_channel_id, c.webhook_resource_id, c.subscription_id
		FROM calendars c
		JOIN accounts a ON c.account_id = a.id
		WHERE c.id = $1
	`, calendarID).Scan(
		&provider, &accountID, &encryptedCreds, &tenantID,
		&channelID, &resourceID, &subscriptionID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		log.Printf("[INFO] deregister-webhook: calendar=%s not found — subscription already removed or calendar deleted", calendarID)
		return nil
	}
	if err != nil {
		return fmt.Errorf("activity: deregister webhook: failed to fetch calendar: %w", err)
	}

	tenantIDStr := ""
	if tenantID.Valid {
		tenantIDStr = tenantID.String
	}

	creds, err := auth.ResolveOAuthCredentials(a.DB, a.RDB, tenantIDStr, provider, a.PlatformDefaults)
	if err != nil {
		return fmt.Errorf("activity: deregister webhook: failed to resolve credentials: %w", err)
	}
	refreshTokenBytes, err := auth.Decrypt(encryptedCreds, auth.MasterKeySeed)
	if err != nil {
		return fmt.Errorf("activity: deregister webhook: failed to decrypt token: %w", err)
	}

	switch provider {
	case "google":
		if !channelID.Valid || channelID.String == "" {
			return nil
		}
		tokenResp, err := providers.RefreshGoogleAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes))
		if err != nil {
			return fmt.Errorf("activity: deregister webhook: google token refresh failed: %w", err)
		}
		if err := providers.NewGoogleClient(tokenResp.AccessToken).StopWatchChannel(ctx, channelID.String, resourceID.String); err != nil {
			log.Printf("[WARN] deregister-webhook: calendar=%s google StopWatchChannel failed (continuing): %v", calendarID, err)
		} else {
			log.Printf("[INFO] deregister-webhook: calendar=%s google watch channel stopped", calendarID)
		}

	case "outlook":
		if !subscriptionID.Valid || subscriptionID.String == "" {
			return nil
		}
		tokenResp, err := providers.RefreshOutlookAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes), "common")
		if err != nil {
			return fmt.Errorf("activity: deregister webhook: outlook token refresh failed: %w", err)
		}
		if err := providers.NewOutlookClient(tokenResp.AccessToken).DeleteSubscription(ctx, subscriptionID.String); err != nil {
			log.Printf("[WARN] deregister-webhook: calendar=%s outlook DeleteSubscription failed (continuing): %v", calendarID, err)
		} else {
			log.Printf("[INFO] deregister-webhook: calendar=%s outlook subscription deleted", calendarID)
		}
	}

	_, _ = a.DB.ExecContext(ctx, `
		UPDATE calendars
		SET webhook_channel_id = NULL, webhook_resource_id = NULL,
		    webhook_expires_at = NULL, webhook_channel_token = NULL,
		    subscription_id = NULL, updated_at = NOW()
		WHERE id = $1
	`, calendarID)

	return nil
}

// waitForSyncSlot tries to acquire a concurrent sync slot, polling at short
// intervals rather than returning immediately on a full counter. This avoids
// routing every "slots full" case through Cadence's exponential retry queue —
// syncs typically complete in seconds, so a freed slot can be claimed within
// the poll window without ever leaving the activity.
//
// If no slot is available after syncSlotPollTimeout the function returns an
// error so Cadence can schedule a retry with its own back-off.
func waitForSyncSlot(ctx context.Context, rdb *redis.Client, db *sql.DB, provider, tenantID, userID string) error {
	const pollInterval = 250 * time.Millisecond
	const pollTimeout = 10 * time.Second

	deadline := time.Now().Add(pollTimeout)
	for {
		if err := ratelimit.AcquireProviderSync(rdb, db, provider, tenantID, userID); err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			// One final attempt: return whatever the result is.
			return ratelimit.AcquireProviderSync(rdb, db, provider, tenantID, userID)
		}
		activity.RecordHeartbeat(ctx, "waiting-sync-slot")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pollInterval):
		}
	}
}
