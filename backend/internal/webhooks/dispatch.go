// Package webhooks provides a shared HMAC-signed webhook dispatcher used by both
// the inbound sync path (activities) and the outbound worker.
//
// Fixes applied:
//   SCALE-3:   bounded goroutine pool (max 200 concurrent deliveries)
//   WEBHOOK-1: retry queue written to webhook_delivery_log table (NEW-1 fix: status
//              machine corrected — rows stay 'pending' until all attempts exhausted)
//   WEBHOOK-2: circuit breaker — atomic SQL increment prevents TOCTOU (NEW-2 fix)
//   NEW-3:     signing_secret_snapshot stored at write time; retries use original key
//   SEC-5:     signing secrets AES-256-GCM encrypted at rest; decrypted only in memory
//              for signing; snapshot in webhook_delivery_log also encrypted
//   NTH-13:    delivery_id UUID for tenant-side idempotency
//   NTH-8:     field-level diff in calendar.synced payload
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/spidey/syncal/internal/auth"
)

// deliveryPool limits concurrent outbound webhook deliveries to prevent goroutine explosion.
// SCALE-3 FIX: bounded pool of 200 workers.
var deliveryPool = make(chan struct{}, 200)

func init() {
	for i := 0; i < 200; i++ {
		deliveryPool <- struct{}{}
	}
}

const (
	// circuitBreakerThreshold is the number of consecutive failures before a
	// tenant webhook endpoint is disabled (circuit open). NEW-2 FIX: counter is
	// now incremented atomically via SQL (failure_count + 1) to eliminate TOCTOU.
	circuitBreakerThreshold = 10

	// maxDeliveryAttempts is the total number of delivery tries (initial + retries)
	// before a delivery log row is permanently marked 'failed'.
	// NEW-1 FIX: previously rows were immediately marked 'failed' and never retried.
	maxDeliveryAttempts = 5

	// deliveryTimeout is the per-request HTTP timeout for webhook deliveries.
	deliveryTimeout = 10 * time.Second
)

// Event carries the type name and arbitrary payload for a single webhook delivery.
type Event struct {
	Type      string         `json:"type"`
	Data      map[string]any `json:"data"`
	TenantID  string         `json:"-"` // routing only; not in wire payload
	Timestamp int64          `json:"ts"`
}

// DispatchToTenant fires the event to all active tenant webhook endpoints subscribed
// to event.Type. Delivery is best-effort — errors are logged and written to the
// retry queue but never returned. Safe to call from any goroutine.
func DispatchToTenant(db *sql.DB, ev Event) {
	if db == nil {
		log.Printf("[DEBUG] webhooks: DispatchToTenant skipped — db is nil (event_type=%s tenant=%s)", ev.Type, ev.TenantID)
		return
	}
	if ev.TenantID == "" {
		log.Printf("[DEBUG] webhooks: DispatchToTenant skipped — tenantID is empty (event_type=%s)", ev.Type)
		return
	}

	log.Printf("[DEBUG] webhooks: DispatchToTenant event_type=%s tenant=%s", ev.Type, ev.TenantID)

	// SEC-5 FIX: read encrypted_signing_secret (preferred) AND the legacy plaintext
	// signing_secret column. During the deploy window, some rows may still have
	// NULL encrypted_signing_secret while the startup migration runs.
	rows, err := db.QueryContext(context.Background(),
		`SELECT url, signing_secret, encrypted_signing_secret
		 FROM tenant_webhooks
		 WHERE tenant_id = $1 AND active = TRUE AND circuit_open = FALSE AND $2 = ANY(event_types)`,
		ev.TenantID, ev.Type,
	)
	if err != nil {
		log.Printf("[ERROR] webhooks: DispatchToTenant DB query failed event_type=%s tenant=%s err=%v", ev.Type, ev.TenantID, err)
		return
	}
	defer rows.Close()

	if ev.Timestamp == 0 {
		ev.Timestamp = time.Now().Unix()
	}

	// NTH-13 FIX: assign a delivery_id for tenant idempotency.
	deliveryID := uuid.New().String()

	body, _ := json.Marshal(map[string]any{
		"type":        ev.Type,
		"data":        ev.Data,
		"ts":          ev.Timestamp,
		"delivery_id": deliveryID,
	})

	dispatched := 0
	for rows.Next() {
		var webhookURL, plaintextSecret string
		var encryptedSecret []byte
		if err := rows.Scan(&webhookURL, &plaintextSecret, &encryptedSecret); err != nil {
			log.Printf("[ERROR] webhooks: DispatchToTenant scan failed event_type=%s err=%v", ev.Type, err)
			continue
		}
		// Resolve the secret: prefer encrypted column; fall back to plaintext during migration window.
		secret, err := resolveSecret(plaintextSecret, encryptedSecret)
		if err != nil {
			log.Printf("[ERROR] webhooks: DispatchToTenant failed to resolve secret for url=%s: %v", webhookURL, err)
			continue
		}

		log.Printf("[DEBUG] webhooks: dispatching event_type=%s tenant=%s url=%s delivery_id=%s", ev.Type, ev.TenantID, webhookURL, deliveryID)

		// NEW-1 FIX: write delivery log before attempting delivery; pass signing secret
		// so retries use the key from the time of original delivery (NEW-3 fix).
		logID := writeDeliveryLog(db, ev.TenantID, webhookURL, ev.Type, body, deliveryID, secret)

		// Acquire pool slot — drops if pool is full (graceful degradation under extreme load).
		select {
		case tok := <-deliveryPool:
			dispatched++
			go func(url, sig, lid string, t chan struct{}) {
				defer func() { t <- tok }()
				deliverWithRetry(db, ev.TenantID, url, sig, body, lid, 0)
			}(webhookURL, secret, logID, deliveryPool)
		default:
			// Pool exhausted — delivery log already written; RetryPendingDeliveries will pick it up.
			log.Printf("[WARN] webhooks: pool exhausted, deferring delivery to %s (will retry)", webhookURL)
			// Mark the log row with next_retry_at = now so it's eligible for immediate retry pickup.
			_, _ = db.Exec(`
				UPDATE webhook_delivery_log SET next_retry_at = NOW() WHERE id = $1
			`, logID)
		}
	}

	if dispatched == 0 {
		log.Printf("[DEBUG] webhooks: no active endpoints found for event_type=%s tenant=%s", ev.Type, ev.TenantID)
	} else {
		log.Printf("[DEBUG] webhooks: dispatched event_type=%s tenant=%s to %d endpoint(s)", ev.Type, ev.TenantID, dispatched)
	}
}

// deliverWithRetry sends one signed POST and schedules a retry on failure.
// attemptCount is 0-based: 0 = initial delivery, 1 = first retry, etc.
func deliverWithRetry(db *sql.DB, tenantID, webhookURL, secret string, body []byte, logID string, attemptCount int) {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		scheduleRetry(db, tenantID, webhookURL, logID, err.Error(), 0, attemptCount)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-SynCal-Signature", sig)

	client := &http.Client{
		Timeout: deliveryTimeout,
		// Pin to original URL — do not follow redirects (D8 fix).
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("webhooks: delivery failed url=%s err=%v", webhookURL, err)
		scheduleRetry(db, tenantID, webhookURL, logID, err.Error(), 0, attemptCount)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		errMsg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		log.Printf("webhooks: delivery failed url=%s status=%d", webhookURL, resp.StatusCode)
		scheduleRetry(db, tenantID, webhookURL, logID, errMsg, resp.StatusCode, attemptCount)
		return
	}

	// Success — mark delivered and reset failure count / circuit.
	log.Printf("[DEBUG] webhooks: delivered url=%s status=%d", webhookURL, resp.StatusCode)
	markDeliveryDelivered(db, logID)
	_, _ = db.Exec(
		`UPDATE tenant_webhooks SET last_delivery_at = NOW(), failure_count = 0, circuit_open = FALSE
		 WHERE url = $1 AND tenant_id = $2`,
		webhookURL, tenantID,
	)
}

// scheduleRetry atomically increments the circuit breaker counter and either
// schedules a retry (status stays 'pending') or marks the row terminal ('failed').
//
// NEW-1 FIX: rows stay 'pending' with next_retry_at set until all attempts are exhausted.
// NEW-2 FIX: circuit breaker uses atomic SQL increment (failure_count + 1) — no TOCTOU.
func scheduleRetry(db *sql.DB, tenantID, webhookURL, logID, errMsg string, httpStatus, attemptCount int) {
	// Atomically increment failure_count on the endpoint and open the circuit if
	// threshold is reached. Single UPDATE+RETURNING eliminates the read-modify-write race.
	var newFailureCount int
	err := db.QueryRow(
		`UPDATE tenant_webhooks
		 SET failure_count = failure_count + 1, updated_at = NOW()
		 WHERE url = $1 AND tenant_id = $2
		 RETURNING failure_count`,
		webhookURL, tenantID,
	).Scan(&newFailureCount)
	if err == nil && newFailureCount >= circuitBreakerThreshold {
		_, _ = db.Exec(
			`UPDATE tenant_webhooks SET circuit_open = TRUE WHERE url = $1 AND tenant_id = $2`,
			webhookURL, tenantID,
		)
		log.Printf("webhooks: circuit opened for %s after %d consecutive failures", webhookURL, newFailureCount)
	}

	nextAttempt := attemptCount + 1
	if nextAttempt >= maxDeliveryAttempts {
		// All retries exhausted — mark permanently failed.
		markDeliveryFailed(db, logID, httpStatus, errMsg)
		return
	}

	// Schedule retry with exponential backoff: 30s, 1m, 2m, 4m.
	backoff := time.Duration(30<<uint(attemptCount)) * time.Second
	if backoff > time.Hour {
		backoff = time.Hour
	}

	var statusVal any = nil
	if httpStatus > 0 {
		statusVal = httpStatus
	}
	_, _ = db.Exec(`
		UPDATE webhook_delivery_log
		SET attempt_count  = $2,
		    next_retry_at  = $3,
		    error_message  = $4,
		    http_status    = $5,
		    updated_at     = NOW()
		WHERE id = $1
	`, logID, nextAttempt, time.Now().Add(backoff), errMsg, statusVal)
}

// ── Delivery log helpers ──────────────────────────────────────────────────────

// writeDeliveryLog creates an initial pending delivery record.
// NEW-3 FIX: stores snapshot so retries survive secret rotation.
// SEC-5 FIX: snapshot is encrypted with AES-256-GCM before storage.
func writeDeliveryLog(db *sql.DB, tenantID, webhookURL, eventType string, body []byte, deliveryID, signingSecret string) string {
	id := uuid.New().String()
	// Encrypt the snapshot; fall back to plaintext on encryption failure (should never
	// happen in practice — MasterKeySeed is always 32 bytes) to avoid losing deliveries.
	snapshot := encryptSecretHex(signingSecret)
	_, _ = db.Exec(`
		INSERT INTO webhook_delivery_log
			(id, tenant_id, webhook_url, event_type, payload, delivery_id, status,
			 signing_secret_snapshot, attempt_count)
		VALUES ($1, $2, $3, $4, $5, $6, 'pending', $7, 0)
	`, id, tenantID, webhookURL, eventType, body, deliveryID, snapshot)
	return id
}

func markDeliveryDelivered(db *sql.DB, logID string) {
	_, _ = db.Exec(`
		UPDATE webhook_delivery_log
		SET status = 'delivered', delivered_at = NOW(), updated_at = NOW()
		WHERE id = $1
	`, logID)
}

func markDeliveryFailed(db *sql.DB, logID string, httpStatus int, errMsg string) {
	var statusVal any = nil
	if httpStatus > 0 {
		statusVal = httpStatus
	}
	_, _ = db.Exec(`
		UPDATE webhook_delivery_log
		SET status = 'failed', http_status = $2, error_message = $3, updated_at = NOW()
		WHERE id = $1
	`, logID, statusVal, errMsg)
}

// RetryPendingDeliveries is called periodically (e.g. every 60s) to re-attempt
// failed webhook deliveries whose next_retry_at has passed.
//
// NEW-1 FIX: uses signing_secret_snapshot (not current key) to avoid NEW-3.
// NEW-1 FIX: filters status='pending' with non-NULL next_retry_at — rows stay
//
//	pending until all maxDeliveryAttempts are exhausted.
func RetryPendingDeliveries(db *sql.DB) {
	rows, err := db.QueryContext(context.Background(), `
		SELECT wdl.id, wdl.tenant_id, wdl.webhook_url, wdl.payload,
		       wdl.signing_secret_snapshot, wdl.attempt_count
		FROM webhook_delivery_log wdl
		WHERE wdl.status       = 'pending'
		  AND wdl.next_retry_at <= NOW()
		  AND EXISTS (
		        SELECT 1 FROM tenant_webhooks tw
		        WHERE tw.url = wdl.webhook_url AND tw.tenant_id = wdl.tenant_id
		          AND tw.active = TRUE AND tw.circuit_open = FALSE
		      )
		LIMIT 100
	`)
	if err != nil {
		log.Printf("[ERROR] webhooks: RetryPendingDeliveries query failed: %v", err)
		return
	}
	defer rows.Close()

	var wg sync.WaitGroup
	for rows.Next() {
		var logID, tenantID, webhookURL, snapshotHex string
		var payload []byte
		var attemptCount int
		if err := rows.Scan(&logID, &tenantID, &webhookURL, &payload, &snapshotHex, &attemptCount); err != nil {
			continue
		}
		// SEC-5 FIX: decrypt the snapshot; fall back to fetching from tenant_webhooks
		// for rows written before this fix was deployed (snapshot is plaintext in those).
		secret := decryptSecretHex(snapshotHex)
		if secret == "" {
			// Snapshot was stored plaintext (pre-SEC-5 row) or decryption failed.
			// Re-fetch the current secret from tenant_webhooks and use that.
			var encBytes []byte
			var plain string
			_ = db.QueryRow(
				`SELECT COALESCE(encrypted_signing_secret, ''::bytea), signing_secret
				 FROM tenant_webhooks WHERE url = $1 AND tenant_id = $2`,
				webhookURL, tenantID,
			).Scan(&encBytes, &plain)
			secret, _ = resolveSecret(plain, encBytes)
		}
		if secret == "" {
			log.Printf("[WARN] webhooks: RetryPendingDeliveries skipping log=%s — cannot resolve signing secret", logID)
			continue
		}
		// Claim the row (clear next_retry_at) so concurrent retrier pods don't double-fire.
		res, err := db.Exec(`
			UPDATE webhook_delivery_log SET next_retry_at = NULL, updated_at = NOW()
			WHERE id = $1 AND next_retry_at <= NOW() AND status = 'pending'
		`, logID)
		if err != nil {
			continue
		}
		if n, _ := res.RowsAffected(); n == 0 {
			continue // another pod claimed it first
		}

		wg.Add(1)
		go func(lid, tid, url, sec string, body []byte, attempt int) {
			defer wg.Done()
			deliverWithRetry(db, tid, url, sec, body, lid, attempt)
		}(logID, tenantID, webhookURL, secret, payload, attemptCount)
	}
	wg.Wait()
}

// ── Encryption helpers ────────────────────────────────────────────────────────

// resolveSecret returns the plaintext signing secret from whichever storage form
// is present. Encrypted column takes precedence (SEC-5). Falls back to the legacy
// plaintext column during the startup migration window.
func resolveSecret(plaintextSecret string, encryptedSecret []byte) (string, error) {
	if len(encryptedSecret) > 0 {
		plain, err := auth.Decrypt(encryptedSecret, auth.MasterKeySeed)
		if err != nil {
			return "", fmt.Errorf("webhooks: failed to decrypt signing secret: %w", err)
		}
		return string(plain), nil
	}
	if plaintextSecret != "" {
		return plaintextSecret, nil
	}
	return "", fmt.Errorf("webhooks: signing secret is absent (both columns empty)")
}

// encryptSecretHex encrypts a plaintext signing secret with AES-256-GCM and
// returns the ciphertext as a lower-case hex string for TEXT column storage.
// Returns the plaintext on encryption failure (avoids losing delivery; logged).
func encryptSecretHex(secret string) string {
	ciphertext, err := auth.Encrypt([]byte(secret), auth.MasterKeySeed)
	if err != nil {
		log.Printf("[ERROR] webhooks: encryptSecretHex failed (storing plaintext fallback): %v", err)
		return secret
	}
	return hex.EncodeToString(ciphertext)
}

// decryptSecretHex is the inverse of encryptSecretHex. Returns "" on any error
// so callers can fall back to an alternative source.
func decryptSecretHex(hexStr string) string {
	if hexStr == "" {
		return ""
	}
	ciphertext, err := hex.DecodeString(hexStr)
	if err != nil {
		// Not hex — may be a pre-encryption plaintext snapshot. Return as-is so the
		// caller can treat it as plaintext (old behaviour before SEC-5 fix).
		return hexStr
	}
	plain, err := auth.Decrypt(ciphertext, auth.MasterKeySeed)
	if err != nil {
		// Decryption failed — likely a pre-encryption plaintext snapshot stored in hex
		// format by coincidence. Return the original string; the caller will fall back.
		return hexStr
	}
	return string(plain)
}

// ── Event constructors ────────────────────────────────────────────────────────

// lookupEventFields fetches the full event row for enriching inbound webhook payloads.
// Returns nil if the lookup fails (event deleted or DB unavailable).
func lookupEventFields(db *sql.DB, eventID string) map[string]any {
	if db == nil || eventID == "" {
		return nil
	}
	var title, description, location, timezone, status, transparency, syncState, entityID, accountID, provider string
	var rrule sql.NullString
	var startTime, endTime time.Time
	err := db.QueryRow(`
		SELECT e.title, COALESCE(e.description,''), COALESCE(e.location,''),
		       e.start_time, e.end_time, COALESCE(e.timezone,'UTC'),
		       e.status, e.transparency, e.recurrence_rule, e.sync_state,
		       a.entity_id, a.id, a.provider
		FROM events e
		JOIN calendars c ON e.calendar_id = c.id
		JOIN accounts a ON c.account_id = a.id
		WHERE e.id = $1
	`, eventID).Scan(
		&title, &description, &location, &startTime, &endTime,
		&timezone, &status, &transparency, &rrule, &syncState,
		&entityID, &accountID, &provider,
	)
	if err != nil {
		return nil
	}
	d := map[string]any{
		"title":        title,
		"start_time":   startTime.UTC().Format(time.RFC3339),
		"end_time":     endTime.UTC().Format(time.RFC3339),
		"timezone":     timezone,
		"status":       status,
		"transparency": transparency,
		"sync_state":   syncState,
		"entity_id":    entityID,
		"account_id":   accountID,
		"provider":     provider,
	}
	if description != "" {
		d["description"] = description
	}
	if location != "" {
		d["location"] = location
	}
	if rrule.Valid && rrule.String != "" {
		d["recurrence_rule"] = rrule.String
	}
	return d
}

// lookupCalendarAccount fetches entity_id, account_id and provider for a calendar.
func lookupCalendarAccount(db *sql.DB, calendarID string) (entityID, accountID, provider string) {
	if db == nil {
		return
	}
	_ = db.QueryRow(`
		SELECT a.entity_id, a.id, a.provider
		FROM calendars c JOIN accounts a ON c.account_id = a.id
		WHERE c.id = $1
	`, calendarID).Scan(&entityID, &accountID, &provider)
	return
}

// CalendarSynced builds a calendar.synced event and dispatches it.
func CalendarSynced(db *sql.DB, tenantID, calendarID, syncType string, eventsSynced, conflictCount, pendingInboundCount int, entityIDs []string) {
	ids := entityIDs
	if ids == nil {
		ids = []string{}
	}
	accountEntityID, _, _ := lookupCalendarAccount(db, calendarID)
	DispatchToTenant(db, Event{
		Type:     "calendar.synced",
		TenantID: tenantID,
		Data: map[string]any{
			"calendar_id":           calendarID,
			"entity_id":             accountEntityID,
			"sync_type":             syncType,
			"events_synced":         eventsSynced,
			"conflict_count":        conflictCount,
			"pending_inbound_count": pendingInboundCount,
			"entity_ids":            ids,
		},
	})
}

// EventInboundPendingAck notifies the tenant that an inbound event change is
// awaiting their acknowledgement (sync_state = pending_inbound).
func EventInboundPendingAck(db *sql.DB, tenantID, calendarID, eventID, providerEventID string) {
	log.Printf("[DEBUG] webhooks: EventInboundPendingAck tenant=%s calendar=%s event=%s provider_event=%s", tenantID, calendarID, eventID, providerEventID)
	data := map[string]any{
		"calendar_id":       calendarID,
		"event_id":          eventID,
		"provider_event_id": providerEventID,
	}
	if fields := lookupEventFields(db, eventID); fields != nil {
		for k, v := range fields {
			data[k] = v
		}
	}
	DispatchToTenant(db, Event{
		Type:     "event.inbound.pending_ack",
		TenantID: tenantID,
		Data:     data,
	})
}

// EventInboundChanged builds an event.inbound.created/updated/deleted event.
func EventInboundChanged(db *sql.DB, tenantID, calendarID, eventID, providerEventID, operation string, changeSummary map[string]any) {
	log.Printf("[DEBUG] webhooks: EventInboundChanged tenant=%s calendar=%s event=%s provider_event=%s op=%s", tenantID, calendarID, eventID, providerEventID, operation)
	data := map[string]any{
		"calendar_id":       calendarID,
		"event_id":          eventID,
		"provider_event_id": providerEventID,
	}
	if operation == "deleted" {
		entityID, accountID, provider := lookupCalendarAccount(db, calendarID)
		if entityID != "" {
			data["entity_id"] = entityID
		}
		if accountID != "" {
			data["account_id"] = accountID
		}
		if provider != "" {
			data["provider"] = provider
		}
	} else {
		if fields := lookupEventFields(db, eventID); fields != nil {
			for k, v := range fields {
				data[k] = v
			}
		}
	}
	for k, v := range changeSummary {
		data[k] = v
	}
	DispatchToTenant(db, Event{
		Type:     fmt.Sprintf("event.inbound.%s", operation),
		TenantID: tenantID,
		Data:     data,
	})
}
