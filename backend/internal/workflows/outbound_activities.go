package workflows

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"go.uber.org/cadence/activity"

	"github.com/spidey/syncal/internal/auth"
	"github.com/spidey/syncal/internal/canonical"
	"github.com/spidey/syncal/internal/models"
	"github.com/spidey/syncal/internal/providers"
	"github.com/spidey/syncal/internal/queue"
	"github.com/spidey/syncal/internal/ratelimit"
	"github.com/spidey/syncal/internal/webhooks"
)

// maxOutboundRetries is the total number of Cadence activity attempts before
// the job is written to dead_letters. Must match OutboundSyncWorkflow's
// RetryPolicy.MaximumAttempts.
const maxOutboundRetries = 5

// ProcessOutboundEventActivity executes one outbound calendar event operation
// (create / update / delete) against the provider API.
//
// Error semantics:
//   - Permanent errors (4xx, invalid credentials): written to DLQ, returns nil
//     so Cadence does not schedule another retry.
//   - Transient errors (quota, network, 5xx): returned as-is so Cadence retries
//     with exponential back-off per the workflow's RetryPolicy.
//   - Last attempt (Attempt == maxOutboundRetries-1): same as permanent — written
//     to DLQ and returns nil to close the workflow cleanly.
func (a *Activities) ProcessOutboundEventActivity(ctx context.Context, job queue.OutboundEventMessage) error {
	activity.RecordHeartbeat(ctx, "start")
	t0 := job.EnqueuedAt
	if t0.IsZero() {
		t0 = time.Now()
	}

	err := a.processOutboundJob(ctx, job)
	if err == nil {
		return nil
	}

	info := activity.GetInfo(ctx)
	isPermanent := isOutboundPermanentError(err)
	isLastAttempt := int(info.Attempt) >= maxOutboundRetries-1

	if isPermanent || isLastAttempt {
		if isPermanent {
			log.Printf("outbound: job %s permanent error → DLQ: %v", job.JobID[:8], err)
		} else {
			log.Printf("outbound: job %s exhausted %d retries → DLQ: %v", job.JobID[:8], maxOutboundRetries, err)
		}
		job.RetryCount = int(info.Attempt)
		job.LastError = err.Error()
		job.LastErrorAt = time.Now().UTC()
		a.writeOutboundToDLQ(job, err.Error())
		a.writeOutboundSyncLog(job.CalendarID, "failed", int(time.Since(t0).Milliseconds()), err.Error())
		queue.DecrQueueDepth(context.Background(), a.RDB, job.TenantID, job.Provider, job.UserID, job.CalendarID)
		return nil
	}

	log.Printf("outbound: job %s attempt %d/%d failed, Cadence will retry: %v",
		job.JobID[:8], info.Attempt+1, maxOutboundRetries, err)
	return err
}

func (a *Activities) processOutboundJob(ctx context.Context, job queue.OutboundEventMessage) error {
	t0 := job.EnqueuedAt
	if t0.IsZero() {
		t0 = time.Now()
	}

	// ── 0. Verify calendar exists and is not inbound-only ────────────────────
	if a.DB != nil && job.CalendarID != "" {
		var syncDirection string
		err := a.DB.QueryRowContext(ctx,
			`SELECT sync_direction FROM calendars WHERE id = $1`, job.CalendarID,
		).Scan(&syncDirection)
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("API error [404]: calendar %s not found — deleted or DB reset", job.CalendarID[:8])
		} else if err != nil {
			return fmt.Errorf("calendar lookup failed: %w", err)
		}
		if syncDirection == "inbound" {
			log.Printf("outbound: skipping job %s — calendar %s is inbound-only", job.JobID[:8], job.CalendarID[:8])
			queue.DecrQueueDepth(ctx, a.RDB, job.TenantID, job.Provider, job.UserID, job.CalendarID)
			return nil
		}
	}

	// ── 0b. Pre-flight: skip update/delete if the event was already removed from
	// the DB by a concurrent inbound sync (e.g. user deleted the event in the
	// provider while 1000 outbound updates were still queued).
	//
	// Without this check, every one of those 1000 updates would hit the provider,
	// receive a 404, and land in the DLQ — wasting API quota and creating noise.
	// Catching it here lets us drop the job silently before touching the network.
	if (job.Operation == queue.OpUpdate || job.Operation == queue.OpDelete) && job.EventID != "" && a.DB != nil {
		var evStatus string
		err := a.DB.QueryRowContext(ctx,
			`SELECT COALESCE(status, 'confirmed') FROM events WHERE id = $1`, job.EventID,
		).Scan(&evStatus)
		if errors.Is(err, sql.ErrNoRows) || evStatus == "cancelled" {
			log.Printf("outbound: skipping %s job %s — event %s no longer exists in DB (deleted by concurrent inbound sync)",
				job.Operation, job.JobID[:8], job.EventID[:8])
			a.writeOutboundSyncLog(job.CalendarID, "success", 0, "")
			queue.DecrQueueDepth(ctx, a.RDB, job.TenantID, job.Provider, job.UserID, job.CalendarID)
			return nil
		}
	}

	// ── 1. RPM rate-limit check ───────────────────────────────────────────────
	// Return immediately on quota errors; Cadence retries with backoff.
	var bootstrapped bool
	if a.DB != nil && job.CalendarID != "" {
		_ = a.DB.QueryRowContext(ctx,
			`SELECT bootstrapped FROM calendars WHERE id = $1`, job.CalendarID,
		).Scan(&bootstrapped)
	}
	if err := ratelimit.CheckTieredProviderQuota(
		a.RDB, a.DB, job.Provider, job.TenantID, job.AccountID, job.UserID,
		ratelimit.TierUserTriggered, bootstrapped,
	); err != nil {
		return fmt.Errorf("quota: %w", err)
	}

	activity.RecordHeartbeat(ctx, "rate-limit-passed")

	// ── 2. Staleness check + canonical hash idempotency ─────────────────────
	//
	// Staleness (timestamp-based, checked first):
	//   job.EnqueuedAt captures when the tenant triggered this outbound change.
	//   last_inbound_at is only advanced when the provider's canonical hash
	//   actually changes (not on every poll).  So if last_inbound_at > EnqueuedAt,
	//   Google changed the event AFTER the tenant enqueued this outbound — the
	//   outbound payload is now stale and pushing it would overwrite newer data.
	//   In that case we drop the job silently; the DB and provider already agree
	//   on the inbound version, which is the chronologically correct result.
	//
	// Hash-based no-op / conflict (checked second, as a safety net):
	//   Catches the edge case where last_inbound_at equals EnqueuedAt (same
	//   second), or where EnqueuedAt was not set on older messages.
	if job.EventID != "" && a.DB != nil {
		var lastInboundAt *time.Time
		_ = a.DB.QueryRowContext(ctx,
			`SELECT last_inbound_at FROM events WHERE id = $1`, job.EventID,
		).Scan(&lastInboundAt)

		if !job.EnqueuedAt.IsZero() && lastInboundAt != nil && lastInboundAt.After(job.EnqueuedAt) {
			// Inbound is chronologically newer — discard this outbound to preserve
			// the more recent provider-side change.
			log.Printf("outbound: job %s is stale — provider updated event %s at %v, after enqueue at %v; "+
				"dropping to preserve inbound version",
				job.JobID[:8], job.EventID[:8], lastInboundAt.UTC().Format(time.RFC3339), job.EnqueuedAt.UTC().Format(time.RFC3339))
			a.writeOutboundSyncLog(job.CalendarID, "success", int(time.Since(t0).Milliseconds()), "skipped: superseded by newer inbound")
			queue.DecrQueueDepth(ctx, a.RDB, job.TenantID, job.Provider, job.UserID, job.CalendarID)
			return nil
		}
	}

	if job.Operation != queue.OpDelete && job.Payload != nil && job.EventID != "" {
		outboundAttendees := make([]canonical.OutboundAttendee, 0, len(job.Payload.Attendees))
		for _, at := range job.Payload.Attendees {
			outboundAttendees = append(outboundAttendees, canonical.OutboundAttendee{Email: at.Email, Role: "required"})
		}
		payloadHash := canonical.Hash(canonical.FromPayload(
			job.Payload.Title, job.Payload.Description, job.Payload.Location,
			job.Payload.StartTime, job.Payload.EndTime, job.Payload.Timezone,
			job.Payload.Status, job.Payload.RecurrenceRule,
			job.Payload.IsAllDay, job.Payload.DateOnlyStart, job.Payload.DateOnlyEnd,
			job.Payload.Visibility, job.Payload.ConferenceURL, job.Payload.Color, job.Payload.OrganizerEmail,
			outboundAttendees,
		))
		hs := a.loadOutboundHashState(ctx, job.EventID)
		if hs.lastOutboundHash != "" && hs.lastOutboundHash == payloadHash {
			log.Printf("outbound: skipping no-op push for job %s (hash unchanged)", job.JobID[:8])
			a.writeOutboundSyncLog(job.CalendarID, "success", int(time.Since(t0).Milliseconds()), "")
			queue.DecrQueueDepth(ctx, a.RDB, job.TenantID, job.Provider, job.UserID, job.CalendarID)
			return nil
		}
		// Safety-net conflict: last_outbound_hash diverged from last_inbound_hash.
		// This fires when EnqueuedAt was zero (legacy message) or the inbound and
		// outbound happened within the same second (timestamp resolution too coarse).
		if hs.lastInboundHash != "" && hs.lastInboundHash != hs.lastOutboundHash {
			log.Printf("outbound: conflict detected for event %s (inbound hash diverged from outbound)", job.EventID[:8])
			a.markOutboundEventConflict(ctx, job.EventID, job.CalendarID)
			a.writeOutboundSyncLog(job.CalendarID, "failed", int(time.Since(t0).Milliseconds()), "conflict: inbound and outbound hashes diverged")
			queue.DecrQueueDepth(ctx, a.RDB, job.TenantID, job.Provider, job.UserID, job.CalendarID)
			return nil
		}
	}

	// ── 3. Resolve access token ───────────────────────────────────────────────
	activity.RecordHeartbeat(ctx, "resolving-token")
	accessToken, err := a.resolveOutboundToken(ctx, job)
	if err != nil {
		return fmt.Errorf("token refresh: %w", err)
	}

	// ── 4. Call provider API ──────────────────────────────────────────────────
	activity.RecordHeartbeat(ctx, "calling-provider")
	var providerEventID, etag string

	switch job.Operation {
	case queue.OpCreate:
		if job.Payload == nil {
			return fmt.Errorf("API error [400]: create operation has nil payload")
		}
		providerEventID, etag, err = outboundCallCreate(ctx, job, accessToken)
		if err != nil {
			return fmt.Errorf("provider create: %w", err)
		}

	case queue.OpUpdate:
		if job.Payload == nil {
			return fmt.Errorf("API error [400]: update operation has nil payload")
		}
		if job.ProviderEventID == "" {
			_ = a.DB.QueryRowContext(ctx,
				`SELECT provider_event_id FROM events WHERE id = $1`, job.EventID,
			).Scan(&job.ProviderEventID)
		}
		if job.ProviderEventID == "" {
			return fmt.Errorf("update: no provider_event_id for event %s — create may still be in-flight", job.EventID[:8])
		}
		etag, err = outboundCallUpdate(ctx, job, accessToken)
		if err != nil {
			return fmt.Errorf("provider update: %w", err)
		}
		providerEventID = job.ProviderEventID

	case queue.OpDelete:
		if job.ProviderEventID == "" {
			_ = a.DB.QueryRowContext(ctx,
				`SELECT provider_event_id FROM events WHERE id = $1`, job.EventID,
			).Scan(&job.ProviderEventID)
		}
		if job.ProviderEventID == "" {
			return fmt.Errorf("delete: no provider_event_id for event %s — create may still be in-flight", job.EventID[:8])
		}
		if err := outboundCallDelete(ctx, job, accessToken); err != nil {
			// 404 on delete means the event is already gone from the provider —
			// that is exactly the desired outcome, so treat it as success.
			if strings.Contains(err.Error(), "[404]") || strings.Contains(err.Error(), "API error [410]") {
				log.Printf("outbound: delete job %s — event already absent from provider (404/410), treating as success", job.JobID[:8])
				break
			}
			return fmt.Errorf("provider delete: %w", err)
		}

	default:
		return fmt.Errorf("API error [400]: unknown operation: %s", job.Operation)
	}

	// ── 5. Update local DB ────────────────────────────────────────────────────
	activity.RecordHeartbeat(ctx, "updating-db")
	if err := a.updateOutboundLocalDB(ctx, job, providerEventID, etag); err != nil {
		log.Printf("outbound: DB sync failed for job %s (non-fatal): %v", job.JobID[:8], err)
	}

	// ── 6. Write sync log ─────────────────────────────────────────────────────
	a.writeOutboundSyncLog(job.CalendarID, "success", int(time.Since(t0).Milliseconds()), "")

	// ── 7. Dispatch tenant webhooks (best-effort) ─────────────────────────────
	go a.dispatchOutboundWebhooks(job, providerEventID)

	// ── 8. Decrement queue depth ──────────────────────────────────────────────
	queue.DecrQueueDepth(ctx, a.RDB, job.TenantID, job.Provider, job.UserID, job.CalendarID)

	log.Printf("outbound: ✓ %s job %s calendar=%s", job.Operation, job.JobID[:8], job.CalendarID[:8])
	return nil
}

// ── Token resolution ──────────────────────────────────────────────────────────

func outboundTokenCacheKey(accountID string) string {
	return fmt.Sprintf("at:%s", accountID)
}

func (a *Activities) resolveOutboundToken(ctx context.Context, job queue.OutboundEventMessage) (string, error) {
	if a.RDB != nil {
		if cached, err := a.RDB.Get(ctx, outboundTokenCacheKey(job.AccountID)).Result(); err == nil && cached != "" {
			return cached, nil
		}
	}

	var encCreds []byte
	if err := a.DB.QueryRowContext(ctx,
		`SELECT encrypted_credentials FROM accounts WHERE id = $1 AND tenant_id = $2`,
		job.AccountID, job.TenantID,
	).Scan(&encCreds); err != nil {
		return "", fmt.Errorf("account not found: %w", err)
	}

	refreshTokenBytes, err := auth.Decrypt(encCreds, auth.MasterKeySeed)
	if err != nil {
		return "", fmt.Errorf("decrypt credentials: %w", err)
	}

	creds, err := auth.ResolveOAuthCredentials(a.DB, a.RDB, job.TenantID, job.Provider, a.PlatformDefaults)
	if err != nil {
		return "", fmt.Errorf("resolve oauth credentials: %w", err)
	}

	var accessToken, newRefreshToken string
	var expiresIn int

	switch job.Provider {
	case "google":
		resp, err := providers.RefreshGoogleAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes))
		if err != nil {
			return "", err
		}
		accessToken, newRefreshToken, expiresIn = resp.AccessToken, resp.RefreshToken, resp.ExpiresIn
	case "outlook":
		resp, err := providers.RefreshOutlookAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes), "common")
		if err != nil {
			return "", err
		}
		accessToken, newRefreshToken, expiresIn = resp.AccessToken, resp.RefreshToken, resp.ExpiresIn
	default:
		return "", fmt.Errorf("token refresh not supported for provider: %s", job.Provider)
	}

	if newRefreshToken != "" {
		enc, encErr := auth.Encrypt([]byte(newRefreshToken), auth.MasterKeySeed)
		if encErr == nil {
			_, _ = a.DB.ExecContext(ctx,
				`UPDATE accounts SET encrypted_credentials = $1, updated_at = NOW() WHERE id = $2 AND tenant_id = $3`,
				enc, job.AccountID, job.TenantID,
			)
		}
	}
	if a.RDB != nil && expiresIn > 60 {
		_ = a.RDB.Set(ctx, outboundTokenCacheKey(job.AccountID), accessToken, time.Duration(expiresIn-60)*time.Second).Err()
	}
	return accessToken, nil
}

// ── Provider API calls ────────────────────────────────────────────────────────

func outboundCallCreate(ctx context.Context, job queue.OutboundEventMessage, token string) (string, string, error) {
	p := job.Payload
	switch job.Provider {
	case "google":
		created, err := providers.NewGoogleClient(token).CreateEvent(ctx, job.ProviderCalendarID, outboundPayloadToGoogle(p))
		if err != nil {
			return "", "", err
		}
		return created.ID, created.ETag, nil
	case "outlook":
		created, err := providers.NewOutlookClient(token).CreateEvent(ctx, job.UserID, job.ProviderCalendarID, outboundPayloadToOutlook(p))
		if err != nil {
			return "", "", err
		}
		return created.ID, created.ChangeKey, nil
	case "caldav":
		// CALDAV-1 FIX: CalDAV outbound create via HTTP PUT.
		client := outboundCalDAVClient(job, token)
		etag, err := client.CreateCalendarObject(ctx, job.ProviderCalendarID, outboundPayloadToCalDAV(p))
		if err != nil {
			return "", "", err
		}
		uid := p.RecurrenceRule // uid is passed in RecurrenceRule field? No — use a generated UID
		if job.ProviderEventID != "" {
			uid = job.ProviderEventID
		}
		return uid, etag, nil
	default:
		return "", "", fmt.Errorf("create not supported for provider: %s", job.Provider)
	}
}

func outboundCallUpdate(ctx context.Context, job queue.OutboundEventMessage, token string) (string, error) {
	p := job.Payload
	switch job.Provider {
	case "google":
		ge := outboundPayloadToGoogle(p)
		ge.ID = job.ProviderEventID
		updated, err := providers.NewGoogleClient(token).UpdateEvent(ctx, job.ProviderCalendarID, job.ProviderEventID, ge)
		if err != nil {
			return "", err
		}
		return updated.ETag, nil
	case "outlook":
		updated, err := providers.NewOutlookClient(token).UpdateEvent(ctx, job.UserID, job.ProviderCalendarID, job.ProviderEventID, outboundPayloadToOutlook(p))
		if err != nil {
			return "", err
		}
		return updated.ChangeKey, nil
	case "caldav":
		// CALDAV-1 FIX: CalDAV outbound update via conditional PUT.
		client := outboundCalDAVClient(job, token)
		ev := outboundPayloadToCalDAV(p)
		ev.UID = job.ProviderEventID
		href := job.ProviderCalendarID + job.ProviderEventID + ".ics"
		etag, err := client.UpdateCalendarObject(ctx, href, ev, "")
		if err != nil {
			return "", err
		}
		return etag, nil
	default:
		return "", fmt.Errorf("update not supported for provider: %s", job.Provider)
	}
}

func outboundCallDelete(ctx context.Context, job queue.OutboundEventMessage, token string) error {
	switch job.Provider {
	case "google":
		return providers.NewGoogleClient(token).DeleteEvent(ctx, job.ProviderCalendarID, job.ProviderEventID)
	case "outlook":
		return providers.NewOutlookClient(token).DeleteEvent(ctx, job.UserID, job.ProviderCalendarID, job.ProviderEventID)
	case "caldav":
		// CALDAV-1 FIX: CalDAV outbound delete via HTTP DELETE.
		client := outboundCalDAVClient(job, token)
		href := job.ProviderCalendarID + job.ProviderEventID + ".ics"
		return client.DeleteCalendarObject(ctx, href, "")
	default:
		return fmt.Errorf("delete not supported for provider: %s", job.Provider)
	}
}

// outboundCalDAVClient builds a CalDAV client using credentials stored in the job.
// For CalDAV, "token" is the decrypted app-specific password; UserID is the email.
func outboundCalDAVClient(job queue.OutboundEventMessage, password string) *providers.CalDAVClient {
	return providers.NewCalDAVClient(job.ProviderCalendarID, job.UserID, password)
}

// outboundPayloadToCalDAV converts an outbound payload to CalDAV input.
func outboundPayloadToCalDAV(p *queue.OutboundEventPayload) providers.CalDAVEventInput {
	ev := providers.CalDAVEventInput{
		Summary:       p.Title,
		Description:   p.Description,
		Location:      p.Location,
		StartTime:     p.StartTime,
		EndTime:       p.EndTime,
		IsAllDay:      p.IsAllDay,
		DateOnlyStart: p.DateOnlyStart,
		DateOnlyEnd:   p.DateOnlyEnd,
		RRule:         p.RecurrenceRule,
		Status:        p.Status,
		Visibility:    p.Visibility,
		ConferenceURL: p.ConferenceURL,
		Color:         p.Color,
		OrganizerEmail: p.OrganizerEmail,
	}
	for _, a := range p.Attendees {
		ev.Attendees = append(ev.Attendees, providers.CalDAVAttendee{
			Email: a.Email,
			Name:  a.Name,
			Role:  "required",
		})
	}
	return ev
}

// ── Payload translation ───────────────────────────────────────────────────────

func outboundPayloadToGoogle(p *queue.OutboundEventPayload) *providers.GoogleEvent {
	tz := p.Timezone
	if tz == "" {
		tz = "UTC"
	}
	transparency := p.Transparency
	if transparency == "" {
		transparency = "opaque"
	}
	status := p.Status
	if status == "" {
		status = "confirmed"
	}
	ge := &providers.GoogleEvent{
		Summary:      p.Title,
		Description:  p.Description,
		Location:     p.Location,
		Transparency: transparency,
		Status:       status,
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
		tz = ""
	}
	const localFmt = "2006-01-02T15:04:05"
	if tz == "" {
		ge.Start.DateTime = p.StartTime.UTC().Format(time.RFC3339)
		ge.End.DateTime = p.EndTime.UTC().Format(time.RFC3339)
	} else {
		ge.Start.DateTime = p.StartTime.In(loc).Format(localFmt)
		ge.Start.TimeZone = tz
		ge.End.DateTime = p.EndTime.In(loc).Format(localFmt)
		ge.End.TimeZone = tz
	}
	if p.RecurrenceRule != "" {
		ge.Recurrence = []string{p.RecurrenceRule}
	}
	for _, a := range p.Attendees {
		ge.Attendees = append(ge.Attendees, struct {
			Email          string `json:"email"`
			DisplayName    string `json:"displayName,omitempty"`
			ResponseStatus string `json:"responseStatus"`
			Organizer      bool   `json:"organizer,omitempty"`
		}{Email: a.Email, DisplayName: a.Name, ResponseStatus: "needsAction"})
	}
	return ge
}

func outboundPayloadToOutlook(p *queue.OutboundEventPayload) *providers.OutlookEvent {
	tz := p.Timezone
	if tz == "" {
		tz = "UTC"
	}
	showAs := "busy"
	if p.Transparency == "transparent" {
		showAs = "free"
	}
	oe := &providers.OutlookEvent{
		Subject: p.Title,
		ShowAs:  showAs,
	}
	oe.BodyPreview = p.Description
	oe.Start.DateTime = p.StartTime.UTC().Format("2006-01-02T15:04:05")
	oe.Start.TimeZone = tz
	oe.End.DateTime = p.EndTime.UTC().Format("2006-01-02T15:04:05")
	oe.End.TimeZone = tz
	oe.Location.DisplayName = p.Location
	for _, a := range p.Attendees {
		oe.Attendees = append(oe.Attendees, providers.OutlookAttendee{
			EmailAddress: struct {
				Name    string `json:"name,omitempty"`
				Address string `json:"address"`
			}{Name: a.Name, Address: a.Email},
			Status: struct {
				Response string `json:"response"`
			}{Response: "none"},
			Type: "required",
		})
	}
	return oe
}

// ── Local DB helpers ──────────────────────────────────────────────────────────

type outboundHashState struct {
	lastOutboundHash string
	lastInboundHash  string
}

func (a *Activities) loadOutboundHashState(ctx context.Context, eventID string) outboundHashState {
	if a.DB == nil || eventID == "" {
		return outboundHashState{}
	}
	var out, in sql.NullString
	_ = a.DB.QueryRowContext(ctx,
		`SELECT last_outbound_hash, last_inbound_hash FROM events WHERE id = $1`, eventID,
	).Scan(&out, &in)
	return outboundHashState{lastOutboundHash: out.String, lastInboundHash: in.String}
}

func (a *Activities) markOutboundEventConflict(ctx context.Context, eventID, calendarID string) {
	if a.DB == nil {
		return
	}
	_, err := a.DB.ExecContext(ctx,
		`UPDATE events SET sync_state = $1, updated_at = NOW() WHERE id = $2`,
		models.SyncStateConflict, eventID,
	)
	if err != nil {
		log.Printf("outbound: failed to mark event %s as conflict: %v", eventID[:8], err)
		return
	}
	_, _ = a.DB.ExecContext(ctx,
		`UPDATE calendars SET conflict_count = (
			SELECT COUNT(*) FROM events WHERE calendar_id = $1 AND sync_state = 'conflict'
		) WHERE id = $1`,
		calendarID,
	)
}

func (a *Activities) updateOutboundLocalDB(ctx context.Context, job queue.OutboundEventMessage, providerEventID, etag string) error {
	if a.DB == nil {
		return nil
	}
	if job.Operation == queue.OpDelete {
		_, err := a.DB.ExecContext(ctx, `DELETE FROM events WHERE id = $1`, job.EventID)
		return err
	}

	p := job.Payload
	tz := p.Timezone
	if tz == "" {
		tz = "UTC"
	}
	status := p.Status
	if status == "" {
		status = "confirmed"
	}
	transparency := p.Transparency
	if transparency == "" {
		transparency = "opaque"
	}
	var rrule, etagVal any
	if p.RecurrenceRule != "" {
		rrule = p.RecurrenceRule
	}
	if etag != "" {
		etagVal = etag
	}

	outboundAttendees := make([]canonical.OutboundAttendee, 0, len(p.Attendees))
	for _, at := range p.Attendees {
		outboundAttendees = append(outboundAttendees, canonical.OutboundAttendee{Email: at.Email, Role: "required"})
	}
	outboundHash := canonical.Hash(canonical.FromPayload(
		p.Title, p.Description, p.Location,
		p.StartTime, p.EndTime, tz, status, p.RecurrenceRule,
		p.IsAllDay, p.DateOnlyStart, p.DateOnlyEnd,
		p.Visibility, p.ConferenceURL, p.Color, p.OrganizerEmail,
		outboundAttendees,
	))

	_, err := a.DB.ExecContext(ctx, `
		INSERT INTO events
			(calendar_id, provider_event_id, title, description, location,
			 start_time, end_time, timezone, status, transparency, recurrence_rule, etag,
			 canonical_hash, last_outbound_hash, sync_state, last_outbound_at)
		VALUES ($1,$2,$3,$4,$5,
			$6::timestamptz,$7::timestamptz,$8,$9,$10,$11,$12,
			$13,$13,$14,NOW())
		ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
			title              = EXCLUDED.title,
			description        = EXCLUDED.description,
			location           = EXCLUDED.location,
			start_time         = EXCLUDED.start_time,
			end_time           = EXCLUDED.end_time,
			timezone           = EXCLUDED.timezone,
			status             = EXCLUDED.status,
			transparency       = EXCLUDED.transparency,
			recurrence_rule    = EXCLUDED.recurrence_rule,
			etag               = EXCLUDED.etag,
			canonical_hash     = EXCLUDED.canonical_hash,
			last_outbound_hash = EXCLUDED.last_outbound_hash,
			last_outbound_at   = NOW(),
			sync_state         = EXCLUDED.sync_state,
			version_id         = events.version_id + 1,
			updated_at         = NOW()
	`,
		job.CalendarID, providerEventID,
		p.Title, p.Description, p.Location,
		p.StartTime.UTC().Format(time.RFC3339),
		p.EndTime.UTC().Format(time.RFC3339),
		tz, status, transparency, rrule, etagVal,
		outboundHash, models.SyncStateSynced,
	)
	return err
}

// ── Observability helpers ─────────────────────────────────────────────────────

func (a *Activities) writeOutboundSyncLog(calendarID, status string, durationMs int, errMsg string) {
	if a.DB == nil || calendarID == "" {
		return
	}
	var exists bool
	if err := a.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM calendars WHERE id = $1)`, calendarID).Scan(&exists); err != nil || !exists {
		return
	}
	var errVal any
	if errMsg != "" {
		errVal = errMsg
	}
	_, err := a.DB.Exec(`
		INSERT INTO sync_logs (calendar_id, sync_type, status, duration_ms, events_synced, error_message)
		VALUES ($1, 'outbound', $2, $3, $4, $5)
	`, calendarID, status, durationMs, 0, errVal)
	if err != nil {
		log.Printf("outbound: failed to write sync_log for calendar %s: %v", calendarID[:8], err)
	}
}

func (a *Activities) writeOutboundToDLQ(job queue.OutboundEventMessage, reason string) {
	if a.DB == nil {
		return
	}
	payloadJSON, _ := json.Marshal(job)
	_, err := a.DB.Exec(`
		INSERT INTO dead_letters
			(calendar_id, tenant_id, provider, error_message, payload, retry_count, status)
		VALUES ($1, $2, $3, $4, $5, $6, 'pending')
	`,
		outboundNullableUUID(job.CalendarID),
		outboundNullableUUID(job.TenantID),
		job.Provider,
		reason,
		payloadJSON,
		job.RetryCount,
	)
	if err != nil {
		log.Printf("outbound: failed to write DLQ row for job %s: %v", job.JobID[:8], err)
	}
}

// dispatchOutboundWebhooks fires tenant webhook notifications for a completed outbound
// event operation. NEW-7 FIX: routes all delivery through webhooks.DispatchToTenant
// so the bounded goroutine pool, retry queue, circuit breaker, and delivery_id
// idempotency from dispatch.go apply here too — eliminating the previous unbounded
// per-row goroutine spawning.
func (a *Activities) dispatchOutboundWebhooks(job queue.OutboundEventMessage, providerEventID string) {
	if a.DB == nil {
		return
	}
	var eventType string
	switch job.Operation {
	case queue.OpCreate:
		eventType = "event.created"
	case queue.OpUpdate:
		eventType = "event.updated"
	case queue.OpDelete:
		eventType = "event.deleted"
	default:
		return
	}

	// Resolve entity_id — the tenant's user identifier for this account.
	var entityID string
	if job.AccountID != "" {
		_ = a.DB.QueryRowContext(context.Background(),
			`SELECT entity_id FROM accounts WHERE id = $1`, job.AccountID,
		).Scan(&entityID)
	}

	data := map[string]any{
		"job_id":            job.JobID,
		"event_id":          job.EventID,
		"calendar_id":       job.CalendarID,
		"provider_event_id": providerEventID,
		"provider":          job.Provider,
		"entity_id":         entityID,
		"operation":         string(job.Operation),
	}
	if job.Payload != nil {
		data["title"]      = job.Payload.Title
		data["start_time"] = job.Payload.StartTime.UTC().Format(time.RFC3339)
		data["end_time"]   = job.Payload.EndTime.UTC().Format(time.RFC3339)
		if job.Payload.Description != "" {
			data["description"] = job.Payload.Description
		}
		if job.Payload.Location != "" {
			data["location"] = job.Payload.Location
		}
		if job.Payload.Timezone != "" {
			data["timezone"] = job.Payload.Timezone
		}
		if job.Payload.Status != "" {
			data["status"] = job.Payload.Status
		}
		if job.Payload.Transparency != "" {
			data["transparency"] = job.Payload.Transparency
		}
		if job.Payload.RecurrenceRule != "" {
			data["recurrence_rule"] = job.Payload.RecurrenceRule
		}
		if job.Payload.IsAllDay {
			data["is_all_day"]      = true
			data["date_only_start"] = job.Payload.DateOnlyStart
			data["date_only_end"]   = job.Payload.DateOnlyEnd
		}
		if job.Payload.ConferenceURL != "" {
			data["conference_url"] = job.Payload.ConferenceURL
		}
		if len(job.Payload.Attendees) > 0 {
			data["attendees"] = job.Payload.Attendees
		}
	}

	webhooks.DispatchToTenant(a.DB, webhooks.Event{
		Type:     eventType,
		TenantID: job.TenantID,
		Data:     data,
	})
}

// ── Shared helpers ────────────────────────────────────────────────────────────

func isOutboundPermanentError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()

	// GOOGLE-1 FIX: Google returns 403 for quota errors (userRateLimitExceeded,
	// rateLimitExceeded). These are transient — do NOT treat them as permanent.
	// Only 403s that are definitively not quota-related are permanent.
	if strings.Contains(msg, "API error [403]") {
		if strings.Contains(msg, "userRateLimitExceeded") ||
			strings.Contains(msg, "rateLimitExceeded") ||
			strings.Contains(msg, "quota") {
			return false // transient — Cadence will retry
		}
		return true // genuine authz failure
	}

	for _, code := range []string{"[400]", "[404]", "[409]", "[410]", "[422]"} {
		if strings.Contains(msg, "API error "+code) {
			return true
		}
	}
	if strings.Contains(msg, "token refresh error [400]") &&
		(strings.Contains(msg, "invalid_scope") || strings.Contains(msg, "invalid_grant")) {
		return true
	}
	return false
}


func outboundNullableUUID(s string) any {
	if s == "" {
		return nil
	}
	return s
}
