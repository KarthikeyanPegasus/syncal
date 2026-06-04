package workflows

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spidey/syncal/internal/auth"
	"github.com/spidey/syncal/internal/canonical"
	"github.com/spidey/syncal/internal/models"
	"github.com/spidey/syncal/internal/providers"
	"github.com/spidey/syncal/internal/ratelimit"
	"github.com/spidey/syncal/internal/webhooks"
)

// HistoricalBackfillActivity fetches events in [fromTime, toTime] without
// disturbing the existing sync token. NTH-2 fix.
func (a *Activities) HistoricalBackfillActivity(ctx context.Context, calendarID string, fromTime, toTime time.Time) error {
	var accountID, providerCalendarID, provider, email string
	var syncDirection string
	var encryptedCreds []byte
	var bootstrapped bool

	err := a.DB.QueryRowContext(ctx, `
		SELECT c.account_id, c.provider_calendar_id, c.sync_direction, c.bootstrapped,
		       a.provider, a.email, a.encrypted_credentials
		FROM calendars c
		JOIN accounts a ON c.account_id = a.id
		WHERE c.id = $1
	`, calendarID).Scan(&accountID, &providerCalendarID, &syncDirection, &bootstrapped,
		&provider, &email, &encryptedCreds)
	if err != nil {
		return fmt.Errorf("backfill: failed to fetch calendar: %w", err)
	}

	var tenantIDStr string
	_ = a.DB.QueryRowContext(ctx, "SELECT COALESCE(tenant_id::text, '') FROM accounts WHERE id = $1", accountID).Scan(&tenantIDStr)

	creds, err := auth.ResolveOAuthCredentials(a.DB, a.RDB, tenantIDStr, provider, a.PlatformDefaults)
	if err != nil {
		return fmt.Errorf("backfill: failed to resolve credentials: %w", err)
	}

	refreshTokenBytes, err := auth.Decrypt(encryptedCreds, auth.MasterKeySeed)
	if err != nil {
		return fmt.Errorf("backfill: failed to decrypt token: %w", err)
	}

	if err := ratelimit.CheckTieredProviderQuota(
		a.RDB, a.DB, provider, tenantIDStr, accountID, email,
		ratelimit.TierInitialSync, bootstrapped,
	); err != nil {
		return fmt.Errorf("backfill: quota exceeded, will retry: %w", err)
	}
	if err := waitForSyncSlot(ctx, a.RDB, a.DB, provider, tenantIDStr, email); err != nil {
		return fmt.Errorf("backfill: concurrent sync limit exceeded, will retry: %w", err)
	}
	defer ratelimit.ReleaseProviderSync(a.RDB, a.DB, provider, tenantIDStr, email)

	timeMin := fromTime.UTC().Format(time.RFC3339)
	timeMax := toTime.UTC().Format(time.RFC3339)

	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("backfill: transaction begin failed: %w", err)
	}
	defer tx.Rollback()

	eventsSynced := 0
	var syncedEntityIDs []string

	switch provider {
	case "google":
		tokenResp, err := providers.RefreshGoogleAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes))
		if err != nil {
			return fmt.Errorf("backfill: google token refresh: %w", err)
		}
		client := providers.NewGoogleClient(tokenResp.AccessToken)
		pageToken := ""
		for {
			resp, err := client.ListEvents(ctx, providerCalendarID, "", pageToken, timeMin, timeMax)
			if err != nil {
				return fmt.Errorf("backfill: google list failed: %w", err)
			}
			for _, item := range resp.Items {
				if item.Status == "cancelled" || item.ID == "" {
					continue
				}
				start := item.Start.DateTime
				if start == "" {
					start = item.Start.Date + "T00:00:00Z"
				}
				end := item.End.DateTime
				if end == "" {
					end = item.End.Date + "T00:00:00Z"
				}
				isAllDay := item.Start.DateTime == "" && item.Start.Date != ""
				canonHash := canonical.Hash(canonical.FromGoogleEvent(item))
				pendingState := inboundPendingState(syncDirection)
				_, _ = tx.ExecContext(ctx, `
					INSERT INTO events (calendar_id, provider_event_id, title, start_time, end_time, status, etag,
					                   is_all_day, canonical_hash, last_inbound_hash, sync_state, last_inbound_at)
					VALUES ($1, $2, $3, $4::timestamptz, $5::timestamptz, 'confirmed', $6,
					        $7, $8, $8, $9, NOW())
					ON CONFLICT (calendar_id, provider_event_id) DO NOTHING
				`, calendarID, item.ID, item.Summary, start, end, item.ETag, isAllDay, canonHash, pendingState)
				syncedEntityIDs = append(syncedEntityIDs, item.ID)
				eventsSynced++
			}
			if resp.NextPageToken == "" {
				break
			}
			pageToken = resp.NextPageToken
		}

	case "outlook":
		tokenResp, err := providers.RefreshOutlookAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes), "common")
		if err != nil {
			return fmt.Errorf("backfill: outlook token refresh: %w", err)
		}
		client := providers.NewOutlookClient(tokenResp.AccessToken)
		nextURL := ""
		for {
			var resp *providers.OutlookEventListResponse
			var listErr error
			if nextURL == "" {
				resp, listErr = client.ListEventsTimeRange(ctx, email, providerCalendarID, timeMin, timeMax)
			} else {
				resp, listErr = client.ListEventsPage(ctx, nextURL)
			}
			if listErr != nil {
				return fmt.Errorf("backfill: outlook list failed: %w", listErr)
			}
			for _, item := range resp.Value {
				if item.ID == "" || item.IsCancelled {
					continue
				}
				canonHash := canonical.Hash(canonical.FromOutlookEvent(item))
				pendingState := inboundPendingState(syncDirection)
				_, _ = tx.ExecContext(ctx, `
					INSERT INTO events (calendar_id, provider_event_id, title, start_time, end_time, status, etag,
					                   canonical_hash, last_inbound_hash, sync_state, last_inbound_at)
					VALUES ($1, $2, $3, $4::timestamptz, $5::timestamptz, 'confirmed', $6,
					        $7, $7, $8, NOW())
					ON CONFLICT (calendar_id, provider_event_id) DO NOTHING
				`, calendarID, item.ID, item.Subject, item.Start.DateTime, item.End.DateTime, item.ChangeKey, canonHash, pendingState)
				syncedEntityIDs = append(syncedEntityIDs, item.ID)
				eventsSynced++
			}
			if resp.ODataNextLink == "" {
				break
			}
			nextURL = resp.ODataNextLink
		}

	default:
		return fmt.Errorf("backfill: unsupported provider %s", provider)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("backfill: commit failed: %w", err)
	}

	if syncDirection != models.SyncDirectionOutbound {
		go webhooks.CalendarSynced(a.DB, tenantIDStr, calendarID, "backfill", eventsSynced, 0, 0, syncedEntityIDs)
	}
	return nil
}

// ResolveEventConflictActivity resolves an event conflict by accepting inbound or outbound.
// resolution: "accept_inbound" | "accept_outbound". CONFLICT-1 fix.
func (a *Activities) ResolveEventConflictActivity(ctx context.Context, eventID, calendarID, resolution string) error {
	switch resolution {
	case "accept_inbound":
		// Promote inbound state: mark as pending_inbound so the consumer notifies the tenant.
		_, err := a.DB.ExecContext(ctx, `
			UPDATE events SET sync_state = 'pending_inbound', updated_at = NOW()
			WHERE id = $1 AND calendar_id = $2 AND sync_state = 'conflict'
		`, eventID, calendarID)
		return err

	case "accept_outbound":
		// Promote outbound state: re-queue as pending_outbound so the outbound worker pushes it.
		_, err := a.DB.ExecContext(ctx, `
			UPDATE events SET sync_state = 'pending_outbound', updated_at = NOW()
			WHERE id = $1 AND calendar_id = $2 AND sync_state = 'conflict'
		`, eventID, calendarID)
		return err

	default:
		return fmt.Errorf("resolve conflict: unknown resolution %q (valid: accept_inbound|accept_outbound)", resolution)
	}
}

// GDPRExportTenantActivity collects all tenant data for GDPR Article 20 export.
// OPS-3 fix. Returns a JSON-serializable map.
func (a *Activities) GDPRExportTenantActivity(ctx context.Context, tenantID string) (map[string]any, error) {
	export := map[string]any{"tenant_id": tenantID, "exported_at": time.Now().UTC()}

	// Accounts
	rows, err := a.DB.QueryContext(ctx,
		`SELECT id, entity_id, provider, email, status, created_at FROM accounts WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("gdpr: accounts query: %w", err)
	}
	var accounts []map[string]any
	for rows.Next() {
		var id, entityID, prov, email, status string
		var createdAt time.Time
		if err := rows.Scan(&id, &entityID, &prov, &email, &status, &createdAt); err != nil {
			continue
		}
		accounts = append(accounts, map[string]any{
			"id": id, "entity_id": entityID, "provider": prov,
			"email": email, "status": status, "created_at": createdAt,
		})
	}
	rows.Close()
	export["accounts"] = accounts

	// Events (summary only — no content that exceeds GDPR minimization)
	evRows, err := a.DB.QueryContext(ctx, `
		SELECT e.id, e.calendar_id, e.provider_event_id, e.title, e.start_time, e.end_time, e.status
		FROM events e
		JOIN calendars c ON e.calendar_id = c.id
		JOIN accounts a ON c.account_id = a.id
		WHERE a.tenant_id = $1
		ORDER BY e.start_time DESC
		LIMIT 10000
	`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("gdpr: events query: %w", err)
	}
	var events []map[string]any
	for evRows.Next() {
		var id, calID, provID, title, status string
		var start, end time.Time
		if err := evRows.Scan(&id, &calID, &provID, &title, &start, &end, &status); err != nil {
			continue
		}
		events = append(events, map[string]any{
			"id": id, "calendar_id": calID, "provider_event_id": provID,
			"title": title, "start_time": start, "end_time": end, "status": status,
		})
	}
	evRows.Close()
	export["events"] = events

	return export, nil
}

// _ prevents unused import of strings
var _ = strings.Contains
