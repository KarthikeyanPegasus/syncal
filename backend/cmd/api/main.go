package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"encoding/base64"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
	kafka "github.com/segmentio/kafka-go"
	"github.com/spidey/syncal/internal/auth"
	"github.com/spidey/syncal/internal/canonical"
	"github.com/spidey/syncal/internal/config"
	"github.com/spidey/syncal/internal/db"
	"github.com/spidey/syncal/internal/locks"
	"github.com/spidey/syncal/internal/models"
	"github.com/spidey/syncal/internal/providers"
	"github.com/spidey/syncal/internal/queue"
	"github.com/spidey/syncal/internal/ratelimit"
	"github.com/spidey/syncal/internal/webhooks"
	"github.com/spidey/syncal/internal/workflows"
	cadence "go.uber.org/cadence"
	"go.uber.org/cadence/.gen/go/cadence/workflowserviceclient"
	"go.uber.org/cadence/activity"
	cadenceclient "go.uber.org/cadence/client"
	cadenceworker "go.uber.org/cadence/worker"
	"go.uber.org/yarpc"
	"go.uber.org/yarpc/transport/tchannel"
)

// generateNonce creates a cryptographically random hex string for CSRF protection.
func generateNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ──────────────────────────────────────────────────────────────────────────────
// Admin session management (Google OAuth for the dashboard UI)
// ──────────────────────────────────────────────────────────────────────────────

type adminSession struct {
	Email   string    `json:"email"`
	Name    string    `json:"name"`
	Picture string    `json:"picture"`
	Expiry  time.Time `json:"expiry"`
}

const (
	adminSessionPrefix = "admin:session:"
	// adminSessionTTL is the idle window before a dashboard session expires.
	// The session is *sliding*: every authenticated request refreshes it (see
	// refreshAdminSession), so an actively-used dashboard never logs the user
	// out. Only a session left untouched for this whole window expires.
	adminSessionTTL = 30 * 24 * time.Hour
)

func storeAdminSession(ctx context.Context, rdb *redis.Client, token string, s adminSession) {
	data, err := json.Marshal(s)
	if err != nil {
		log.Printf("storeAdminSession: marshal: %v", err)
		return
	}
	if err := rdb.SetEX(ctx, adminSessionPrefix+token, data, adminSessionTTL).Err(); err != nil {
		log.Printf("storeAdminSession: redis: %v", err)
	}
}

// refreshAdminSession extends a live session's lifetime on activity (sliding
// expiration). Called on every authenticated request so a dashboard that is
// being used is never logged out for "inactivity". Best-effort: a failed
// refresh just means the session keeps its previous expiry.
func refreshAdminSession(ctx context.Context, rdb *redis.Client, token string, s adminSession) {
	s.Expiry = time.Now().Add(adminSessionTTL)
	storeAdminSession(ctx, rdb, token, s)
}

func loadAdminSession(ctx context.Context, rdb *redis.Client, token string) (adminSession, bool) {
	data, err := rdb.Get(ctx, adminSessionPrefix+token).Bytes()
	if err != nil {
		return adminSession{}, false
	}
	var s adminSession
	if err := json.Unmarshal(data, &s); err != nil {
		return adminSession{}, false
	}
	return s, true
}

func deleteAdminSession(ctx context.Context, rdb *redis.Client, token string) {
	rdb.Del(ctx, adminSessionPrefix+token)
}

// scanAdminSessions returns all non-expired sessions currently in Redis.
// Used to enrich the people/admin-contacts endpoints with live sign-in state.
func scanAdminSessions(ctx context.Context, rdb *redis.Client) []adminSession {
	var sessions []adminSession
	iter := rdb.Scan(ctx, 0, adminSessionPrefix+"*", 0).Iterator()
	for iter.Next(ctx) {
		data, err := rdb.Get(ctx, iter.Val()).Bytes()
		if err != nil {
			continue
		}
		var s adminSession
		if err := json.Unmarshal(data, &s); err != nil {
			continue
		}
		if time.Now().Before(s.Expiry) {
			sessions = append(sessions, s)
		}
	}
	return sessions
}

type googleTokenInfo struct {
	Email            string `json:"email"`
	Name             string `json:"name"`
	Picture          string `json:"picture"`
	HD               string `json:"hd"`
	Aud              string `json:"aud"`
	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

func (g googleTokenInfo) errorMessage() string {
	if g.ErrorDescription != "" {
		return g.ErrorDescription
	}
	return g.Error
}

func generateAdminToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func extractBearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return ""
	}
	return strings.TrimPrefix(h, "Bearer ")
}

func ginExtractBearerToken(c *gin.Context) string {
	return extractBearerToken(c.Request)
}

// stringArray is a helper for scanning/writing Postgres TEXT[] columns via database/sql.
type stringArray []string

func (a *stringArray) Scan(src interface{}) error {
	if src == nil {
		*a = nil
		return nil
	}
	var s string
	switch v := src.(type) {
	case []byte:
		s = string(v)
	case string:
		s = v
	default:
		return fmt.Errorf("stringArray: unsupported type %T", src)
	}
	// Strip enclosing braces: {a,b,c}
	s = strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(s), "}"), "{")
	if s == "" {
		*a = []string{}
		return nil
	}
	// Split on comma — handles quoted elements with escaped quotes.
	var parts []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, `"`)
		parts = append(parts, p)
	}
	*a = parts
	return nil
}

func (a stringArray) Value() (driver.Value, error) {
	if a == nil {
		return "{}", nil
	}
	quoted := make([]string, len(a))
	for i, v := range a {
		v = strings.ReplaceAll(v, `\`, `\\`)
		v = strings.ReplaceAll(v, `"`, `\"`)
		quoted[i] = `"` + v + `"`
	}
	return "{" + strings.Join(quoted, ",") + "}", nil
}

func adminAuthMiddleware(rdb *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := ginExtractBearerToken(c)
		if token == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized: missing bearer token"})
			c.Abort()
			return
		}
		s, ok := loadAdminSession(c.Request.Context(), rdb, token)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized: session not found"})
			c.Abort()
			return
		}
		if time.Now().After(s.Expiry) {
			deleteAdminSession(c.Request.Context(), rdb, token)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "session expired"})
			c.Abort()
			return
		}
		// Sliding expiration: keep the session alive while the dashboard is in use.
		refreshAdminSession(c.Request.Context(), rdb, token, s)
		c.Set("admin_email", s.Email)
		c.Set("admin_name", s.Name)
		c.Set("admin_picture", s.Picture)
		c.Next()
	}
}

// connectOrAdminMiddleware accepts either an admin session (dashboard path) or
// a short-lived connect token issued by /v1/oauth/callback for the public
// end-user connect portal. Connect tokens are stored in Redis as
// "connect:<token>" → accountID with a 15-minute TTL.
// When a connect token is validated "connect_account_id" is set in the context
// so handlers can enforce that the caller only accesses their own account.
func connectOrAdminMiddleware(rdb *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		if ct := c.GetHeader("X-Connect-Token"); ct != "" {
			if rdb != nil {
				accountID, err := rdb.Get(c.Request.Context(), "connect:"+ct).Result()
				if err == nil && accountID != "" {
					c.Set("connect_account_id", accountID)
					c.Next()
					return
				}
			}
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired connect token"})
			c.Abort()
			return
		}
		// Fall back to admin session.
		token := ginExtractBearerToken(c)
		if token == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			c.Abort()
			return
		}
		s, ok := loadAdminSession(c.Request.Context(), rdb, token)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized: session not found"})
			c.Abort()
			return
		}
		if time.Now().After(s.Expiry) {
			deleteAdminSession(c.Request.Context(), rdb, token)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "session expired"})
			c.Abort()
			return
		}
		c.Set("admin_email", s.Email)
		c.Set("admin_name", s.Name)
		c.Set("admin_picture", s.Picture)
		c.Next()
	}
}

// requirePermIfAdmin behaves like requirePerm but is a no-op when the request
// was authenticated via a connect token (connect_account_id is set), since
// connect tokens are already scoped to a single account.
func requirePermIfAdmin(db *sql.DB, perms ...string) gin.HandlerFunc {
	check := requirePerm(db, perms...)
	return func(c *gin.Context) {
		if c.GetString("connect_account_id") != "" {
			c.Next()
			return
		}
		check(c)
	}
}

// ----------------------------------------------------
// CALENDAR CONTEXT — shared by event R/W handlers
// ----------------------------------------------------

// calendarCtx holds everything needed to call a provider's event API.
type calendarCtx struct {
	calendarID         string
	providerCalendarID string
	provider           string
	email              string // also used as Graph userID for Outlook
	tenantID           string
	accountID          string
	syncDirection      string
	accessToken        string
}

// resolveCalendarCtx loads the calendar+account row, verifies it belongs to tenantID,
// decrypts the stored credentials, and returns a fresh provider access token.
func resolveCalendarCtx(ctx context.Context, db *sql.DB, rdb *redis.Client,
	calendarID, tenantID string, platformDefaults map[string]auth.OAuthCredentials,
) (*calendarCtx, error) {
	var cc calendarCtx
	cc.calendarID = calendarID

	var encCreds []byte
	err := db.QueryRowContext(ctx, `
		SELECT c.provider_calendar_id, c.sync_direction,
		       a.id, a.tenant_id, a.provider, a.email, a.encrypted_credentials
		FROM calendars c
		JOIN accounts a ON c.account_id = a.id
		WHERE c.id = $1 AND a.tenant_id = $2
	`, calendarID, tenantID).Scan(
		&cc.providerCalendarID, &cc.syncDirection,
		&cc.accountID, &cc.tenantID, &cc.provider, &cc.email, &encCreds,
	)
	if err != nil {
		return nil, fmt.Errorf("calendar not found or access denied")
	}

	creds, err := auth.ResolveOAuthCredentials(db, rdb, tenantID, cc.provider, platformDefaults)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve OAuth credentials: %w", err)
	}

	refreshTokenBytes, err := auth.Decrypt(encCreds, auth.MasterKeySeed)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt account credentials: %w", err)
	}
	refreshToken := string(refreshTokenBytes)

	switch cc.provider {
	case "google":
		resp, err := providers.RefreshGoogleAccessToken(ctx, creds.ClientID, creds.ClientSecret, refreshToken)
		if err != nil {
			return nil, fmt.Errorf("failed to refresh Google token: %w", err)
		}
		cc.accessToken = resp.AccessToken
	case "outlook":
		resp, err := providers.RefreshOutlookAccessToken(ctx, creds.ClientID, creds.ClientSecret, refreshToken, "common")
		if err != nil {
			return nil, fmt.Errorf("failed to refresh Outlook token: %w", err)
		}
		cc.accessToken = resp.AccessToken
	}
	// CalDAV / iCal: accessToken stays empty; credentials used directly by those clients.

	return &cc, nil
}

// syncalEventRow is the unified event representation stored in and served from the DB.
type syncalEventRow struct {
	ID              string    `json:"id"`
	CalendarID      string    `json:"calendar_id"`
	ProviderEventID string    `json:"provider_event_id"`
	Provider        string    `json:"provider"`
	Title           string    `json:"title"`
	Description     string    `json:"description"`
	Location        string    `json:"location"`
	StartTime       time.Time `json:"start_time"`
	EndTime         time.Time `json:"end_time"`
	// ProviderStart/ProviderEnd reflect the event's time slot as last seen on the
	// provider — they are always equal to StartTime/EndTime because those values
	// are sourced directly from the provider during every inbound sync.
	ProviderStart   time.Time `json:"provider_start"`
	ProviderEnd     time.Time `json:"provider_end"`
	Timezone        string    `json:"timezone"`
	Status          string    `json:"status"`
	Transparency    string    `json:"transparency"`
	RecurrenceRule  string    `json:"recurrence_rule,omitempty"`
	ETag            string    `json:"etag,omitempty"`
	SyncState       string    `json:"sync_state"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// syncalEventRequest is the provider-agnostic event payload accepted by callers.
type syncalEventRequest struct {
	Title          string              `json:"title" binding:"required"`
	Description    string              `json:"description"`
	Location       string              `json:"location"`
	StartTime      time.Time           `json:"start_time" binding:"required"`
	EndTime        time.Time           `json:"end_time" binding:"required"`
	Timezone       string              `json:"timezone"`
	RecurrenceRule string              `json:"recurrence_rule"`
	Transparency   string              `json:"transparency"`
	Status         string              `json:"status"`
	Attendees      []syncalAttendee    `json:"attendees"`
}

type syncalAttendee struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

// upsertEventRow writes (or replaces) an event in the local DB and returns its SynCal ID.
// It computes and stores the canonical hash so the event participates in the
// idempotency and conflict-detection pipeline even when inserted via the live-fetch path.
func upsertEventRow(ctx context.Context, db *sql.DB,
	calendarID, providerEventID, title, description, location,
	startTime, endTime, tz, status, transparency, rrule, etag,
	syncDirection string,
) (string, error) {
	if tz == "" {
		tz = "UTC"
	}
	if status == "" {
		status = "confirmed"
	}
	if transparency == "" {
		transparency = "opaque"
	}

	// Live-fetched events are inbound — they came from the provider, not the tenant.
	// Use pending_inbound so the tenant can acknowledge them; outbound-only calendars
	// don't need acknowledgement so fall back to synced.
	syncState := models.SyncStatePendingInbound
	if syncDirection == models.SyncDirectionOutbound {
		syncState = models.SyncStateSynced
	}

	// Parse times for canonical hash computation.
	start, _ := time.Parse(time.RFC3339, startTime)
	end, _ := time.Parse(time.RFC3339, endTime)
	canonHash := canonical.Hash(canonical.FromPayload(
		title, description, location, start, end, tz, status, rrule,
		false, "", "", "default", "", "", "",
		nil,
	))

	var id string
	err := db.QueryRowContext(ctx, `
		INSERT INTO events
			(calendar_id, provider_event_id, title, description, location,
			 start_time, end_time, timezone, status, transparency, recurrence_rule, etag,
			 canonical_hash, last_inbound_hash, sync_state,
			 last_inbound_at, provider_start_time, provider_end_time)
		VALUES ($1,$2,$3,$4,$5,
			$6::timestamptz,$7::timestamptz,$8,$9,$10,$11,$12,
			$13,$13,$14,
			NOW(), $6::timestamptz, $7::timestamptz)
		ON CONFLICT (calendar_id, provider_event_id) DO UPDATE SET
			title               = EXCLUDED.title,
			description         = EXCLUDED.description,
			location            = EXCLUDED.location,
			start_time          = EXCLUDED.start_time,
			end_time            = EXCLUDED.end_time,
			timezone            = EXCLUDED.timezone,
			status              = EXCLUDED.status,
			transparency        = EXCLUDED.transparency,
			recurrence_rule     = EXCLUDED.recurrence_rule,
			etag                = EXCLUDED.etag,
			canonical_hash      = EXCLUDED.canonical_hash,
			last_inbound_hash   = EXCLUDED.last_inbound_hash,
			provider_start_time = EXCLUDED.start_time,
			provider_end_time   = EXCLUDED.end_time,
			last_inbound_at     = NOW(),
			sync_state          = CASE WHEN events.sync_state = 'conflict' THEN events.sync_state
			                          ELSE EXCLUDED.sync_state END,
			version_id          = events.version_id + 1,
			updated_at          = NOW()
		RETURNING id
	`, calendarID, providerEventID, title, description, location,
		startTime, endTime, tz, status, transparency, nullStr(rrule), nullStr(etag),
		canonHash, syncState,
	).Scan(&id)
	return id, err
}

func nullStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

// ──────────────────────────────────────────────────────────────────────────────
// CALENDAR META — lightweight lookup without token refresh (used by async path)
// ──────────────────────────────────────────────────────────────────────────────

// calendarMeta is the minimal routing envelope needed to build an OutboundEventMessage.
type calendarMeta struct {
	providerCalendarID string
	provider           string
	email              string // account email; doubles as Outlook Graph userID
	accountID          string
	syncDirection      string
}

// lookupCalendarMeta queries the calendar+account row and verifies tenant ownership
// without performing any token refresh.  Use this on the async (202) write path.
func lookupCalendarMeta(ctx context.Context, db *sql.DB, calendarID, tenantID string) (*calendarMeta, error) {
	if db == nil {
		return nil, fmt.Errorf("database unavailable")
	}
	var m calendarMeta
	err := db.QueryRowContext(ctx, `
		SELECT c.provider_calendar_id, c.sync_direction,
		       a.id, a.provider, a.email
		FROM calendars c
		JOIN accounts a ON c.account_id = a.id
		WHERE c.id = $1 AND a.tenant_id = $2
	`, calendarID, tenantID).Scan(
		&m.providerCalendarID, &m.syncDirection,
		&m.accountID, &m.provider, &m.email,
	)
	if err != nil {
		return nil, fmt.Errorf("calendar not found or access denied")
	}
	return &m, nil
}

// getKafkaConsumerLag returns the true consumer lag for the webhook-notifications topic:
// lag = Σ (high-water-mark − committed-consumer-offset) per partition.
//
// The inbound consumer uses explicit partition assignment (not a consumer group)
// and stores its committed offset in the worker_offsets Postgres table under
// worker_id = "inbound-consumer". The old consumer-group approach is no longer
// used; querying it would always return a stale/zero offset.
// Returns -1 if Kafka is unreachable.
func getKafkaConsumerLag(db *sql.DB) int64 {
	const topic = "webhook-notifications"

	brokerAddr := os.Getenv("KAFKA_BROKER")
	if brokerAddr == "" {
		brokerAddr = "localhost:9092"
	}

	conn, err := kafka.Dial("tcp", brokerAddr)
	if err != nil {
		return -1
	}
	defer conn.Close()

	partitions, err := conn.ReadPartitions(topic)
	if err != nil {
		return -1
	}

	var totalLag int64
	for _, p := range partitions {
		pConn, err := kafka.Dial("tcp", fmt.Sprintf("%s:%d", p.Leader.Host, p.Leader.Port))
		if err != nil {
			continue
		}
		pConn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, highWater, err := pConn.ReadOffsets()
		pConn.Close()
		if err != nil || highWater <= 0 {
			continue
		}

		// Read the committed offset from worker_offsets (written by the inbound consumer).
		var committedOffset int64 = -1
		if db != nil {
			_ = db.QueryRow(
				`SELECT "offset" FROM worker_offsets WHERE worker_id = 'inbound-consumer' AND partition = $1`,
				p.ID,
			).Scan(&committedOffset)
		}

		// No committed offset yet — consumer hasn't processed anything on this partition.
		if committedOffset < 0 {
			totalLag += highWater
			continue
		}

		lag := highWater - (committedOffset + 1)
		if lag < 0 {
			lag = 0
		}
		totalLag += lag
	}
	return totalLag
}

// getOutboundKafkaLag returns the number of messages in syncal-outbound-events
// that have been published but not yet processed by the outbound worker.
//
// Unlike the webhook topic (which uses a consumer group), the outbound worker
// uses explicit partition assignment with committed offsets stored in Redis
// (hot path) and PostgreSQL (durable fallback).
//
// Lag = high-water-mark − (committed offset + 1).
// Returns -1 if Kafka is unreachable.
// Returns 0 if no committed offset is found — this happens on a fresh start
// where the worker begins from kafka.LastOffset; there are no pending messages
// for the current worker run even though historical messages exist in the topic.
func getOutboundKafkaLag(rdb *redis.Client, db *sql.DB) int64 {
	brokerAddr := os.Getenv("KAFKA_BROKER")
	if brokerAddr == "" {
		brokerAddr = "localhost:9092"
	}

	conn, err := kafka.Dial("tcp", brokerAddr)
	if err != nil {
		return -1
	}
	defer conn.Close()

	partitions, err := conn.ReadPartitions(queue.OutboundEventsTopic)
	if err != nil {
		return -1
	}

	var totalLag int64
	for _, p := range partitions {
		pConn, err := kafka.Dial("tcp", fmt.Sprintf("%s:%d", p.Leader.Host, p.Leader.Port))
		if err != nil {
			continue
		}
		pConn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, highWater, err := pConn.ReadOffsets()
		pConn.Close()
		if err != nil || highWater <= 0 {
			continue
		}

		// 1. Try Redis (hot path — written by the outbound worker on every commit).
		var committedOffset int64 = -1
		if rdb != nil {
			if v, err := rdb.Get(context.Background(), fmt.Sprintf("syncal:outbound:offset:%d", p.ID)).Int64(); err == nil {
				committedOffset = v
			}
		}

		// 2. Fall back to PostgreSQL if Redis missed.
		if committedOffset < 0 && db != nil {
			_ = db.QueryRow(
				`SELECT "offset" FROM worker_offsets WHERE worker_id='outbound-consumer' AND partition=$1`, p.ID,
			).Scan(&committedOffset)
		}

		// 3. No committed offset at all — worker started from kafka.LastOffset
		//    and hasn't consumed anything yet (or never ran). Lag is 0 from the
		//    operator's perspective; historical messages before the current start
		//    point are not pending for this worker run.
		if committedOffset < 0 {
			continue
		}

		lag := highWater - (committedOffset + 1)
		if lag < 0 {
			lag = 0
		}
		totalLag += lag
	}
	return totalLag
}

// buildCadenceClient creates a Cadence client for the API server.
// Returns nil (not an error) when CADENCE_SERVICE_ADDR is unset so the API
// can still run without Cadence in local dev.
func buildCadenceClient(cfg *config.Config) cadenceclient.Client {
	if cfg.CadenceServiceAddr == "" {
		log.Println("api: CADENCE_SERVICE_ADDR not set — Cadence StartWorkflow disabled (local mode)")
		return nil
	}
	ch, err := tchannel.NewChannelTransport(tchannel.ServiceName("syncal-api"))
	if err != nil {
		log.Printf("api: cadence tchannel error: %v", err)
		return nil
	}
	dispatcher := yarpc.NewDispatcher(yarpc.Config{
		Name: "syncal-api",
		Outbounds: yarpc.Outbounds{
			"cadence-frontend": {Unary: ch.NewSingleOutbound(cfg.CadenceServiceAddr)},
		},
	})
	if err := dispatcher.Start(); err != nil {
		log.Printf("api: cadence dispatcher start error: %v", err)
		return nil
	}
	svc := workflowserviceclient.New(dispatcher.ClientConfig("cadence-frontend"))
	return cadenceclient.NewClient(svc, cfg.CadenceDomain, &cadenceclient.Options{})
}

// bootCalendarWorkflows starts the two durable Cadence workflows for a freshly
// connected calendar: CalendarSyncWorkflow (runs indefinitely, driven by signals)
// and WebhookRenewalWorkflow (sleeps 5 days then renews the provider watch).
//
// WorkflowID is deterministic so re-connecting the same calendar is idempotent —
// Cadence will return an AlreadyStarted error which we intentionally ignore.
func bootCalendarWorkflows(cadence cadenceclient.Client, taskList, calendarID string) {
	if cadence == nil {
		log.Printf("api: cadence client unavailable — skipping StartWorkflow for calendar %s", calendarID)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	syncOpts := cadenceclient.StartWorkflowOptions{
		ID:                              "calendar-sync-" + calendarID,
		TaskList:                        taskList,
		ExecutionStartToCloseTimeout:    365 * 24 * time.Hour,
		DecisionTaskStartToCloseTimeout: 10 * time.Second,
	}
	_, err := cadence.StartWorkflow(ctx, syncOpts, workflows.CalendarSyncWorkflow, calendarID)
	if err != nil {
		if isAlreadyStarted(err) {
			log.Printf("[WARN] api: CalendarSyncWorkflow already running for calendar %s — RegisterWebhookActivity will NOT re-run with new WEBHOOK_BASE_URL. Use POST /v1/calendars/%s/re-register-webhook to force re-registration.", calendarID, calendarID)
		} else {
			log.Printf("api: StartWorkflow CalendarSyncWorkflow failed for %s: %v", calendarID, err)
		}
	} else {
		log.Printf("api: CalendarSyncWorkflow started for calendar %s", calendarID)
	}

	renewOpts := cadenceclient.StartWorkflowOptions{
		ID:                              "calendar-renewal-" + calendarID,
		TaskList:                        taskList,
		ExecutionStartToCloseTimeout:    365 * 24 * time.Hour,
		DecisionTaskStartToCloseTimeout: 10 * time.Second,
	}
	_, err = cadence.StartWorkflow(ctx, renewOpts, workflows.WebhookRenewalWorkflow, calendarID)
	if err != nil && !isAlreadyStarted(err) {
		log.Printf("api: StartWorkflow WebhookRenewalWorkflow failed for %s: %v", calendarID, err)
	} else {
		log.Printf("api: WebhookRenewalWorkflow started for calendar %s", calendarID)
	}
}

func isAlreadyStarted(err error) bool {
	if err == nil {
		return false
	}
	// Cadence returns a WorkflowExecutionAlreadyStartedError for duplicate IDs.
	type alreadyStarted interface{ IsAlreadyStartedError() bool }
	if ae, ok := err.(alreadyStarted); ok {
		return ae.IsAlreadyStartedError()
	}
	return false
}

func sqlDB(appDB *db.DB) *sql.DB {
	if appDB == nil {
		return nil
	}
	return appDB.DB
}

// min8 returns min(len(s), 8) — used to safely truncate IDs in display keys.
func min8(s string) int {
	if len(s) < 8 {
		return len(s)
	}
	return 8
}

// isGlobalAdmin returns true when email has a role='admin' entry with tenant_id='*'.
func isGlobalAdmin(ctx context.Context, db *sql.DB, email string) bool {
	if db == nil {
		return false
	}
	qctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var role string
	db.QueryRowContext(qctx,
		`SELECT role FROM rbac WHERE user_email = $1 AND tenant_id = '*'`, email,
	).Scan(&role)
	return role == "admin"
}

// isAdminFor returns true when email is a global admin OR has role='admin' for tenantID.
func isAdminFor(ctx context.Context, db *sql.DB, email, tenantID string) bool {
	if isGlobalAdmin(ctx, db, email) {
		return true
	}
	if db == nil {
		return false
	}
	var role string
	db.QueryRowContext(ctx,
		`SELECT role FROM rbac WHERE user_email = $1 AND tenant_id = $2`, email, tenantID,
	).Scan(&role)
	return role == "admin"
}

// requirePerm returns a Gin middleware that enforces:
//  1. A valid admin session (admin_email must already be set by adminAuthMiddleware).
//  2. The signed-in user holds at least one of the given permission strings for the
//     resolved tenant, OR they are a global admin.
//
// Tenant resolution order (first non-empty value wins):
//   - ?tenant_id= query parameter
//   - :id path parameter that matches a tenants row
//   - :id path parameter that matches an accounts row  → account.tenant_id
//   - :id path parameter that matches a calendars row  → calendar→account.tenant_id
func requirePerm(db *sql.DB, perms ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if db == nil {
			c.Next() // no DB in local dev — allow through
			return
		}
		email := c.GetString("admin_email")
		if email == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}

		// Use context.Background() — not c.Request.Context() — so that a
		// browser connection drop (tab switch, navigation, network blip) cannot
		// cancel the RBAC query and turn a DB abort into a silent 403.
		qctx, qcancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer qcancel()

		// Global admin check with explicit error handling: a DB failure here
		// must return 503, not silently fall through to "insufficient permissions".
		var globalRole string
		err := db.QueryRowContext(qctx,
			`SELECT role FROM rbac WHERE user_email=$1 AND tenant_id='*'`, email,
		).Scan(&globalRole)
		if err != nil && err != sql.ErrNoRows {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "permission check unavailable"})
			return
		}
		if globalRole == "admin" {
			c.Next()
			return
		}

		// Resolve tenant ID from the request.
		tenantID := c.Query("tenant_id")
		if tenantID == "" {
			if id := c.Param("id"); id != "" {
				var exists bool
				_ = db.QueryRowContext(qctx,
					`SELECT EXISTS(SELECT 1 FROM tenants WHERE id=$1)`, id,
				).Scan(&exists)
				if exists {
					tenantID = id
				}
				if tenantID == "" {
					_ = db.QueryRowContext(qctx,
						`SELECT tenant_id FROM accounts WHERE id=$1`, id,
					).Scan(&tenantID)
				}
				if tenantID == "" {
					_ = db.QueryRowContext(qctx,
						`SELECT a.tenant_id FROM calendars c JOIN accounts a ON c.account_id=a.id WHERE c.id=$1`, id,
					).Scan(&tenantID)
				}
			}
		}

		if tenantID == "" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "insufficient permissions"})
			return
		}

		// Check tenant-specific permissions first; fall back to global row
		// (tenant_id='*'). Auto-grant and setup-admin write global rows, so
		// without the fallback a globally-permissioned user 403s on every
		// endpoint that resolves a specific tenant. DB errors return 503.
		var userPerms stringArray
		err = db.QueryRowContext(qctx,
			`SELECT permissions FROM rbac WHERE user_email=$1 AND tenant_id=$2`, email, tenantID,
		).Scan(&userPerms)
		if err != nil && err != sql.ErrNoRows {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "permission check unavailable"})
			return
		}
		if len(userPerms) == 0 {
			err = db.QueryRowContext(qctx,
				`SELECT permissions FROM rbac WHERE user_email=$1 AND tenant_id='*'`, email,
			).Scan(&userPerms)
			if err != nil && err != sql.ErrNoRows {
				c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "permission check unavailable"})
				return
			}
		}

		for _, up := range userPerms {
			if up == "admin" {
				c.Next()
				return
			}
			for _, p := range perms {
				if up == p {
					c.Next()
					return
				}
			}
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "insufficient permissions"})
	}
}

func main() {
	cfg := config.Load()

	// platformDefaults maps provider name to the platform-level OAuth credentials
	// loaded from config. Per-tenant overrides are resolved at request time by
	// auth.ResolveOAuthCredentials via the tenant_oauth_configs table.
	platformDefaults := map[string]auth.OAuthCredentials{
		"google":  {ClientID: cfg.Providers.GoogleClientID, ClientSecret: cfg.Providers.GoogleClientSecret},
		"outlook": {ClientID: cfg.Providers.OutlookClientID, ClientSecret: cfg.Providers.OutlookClientSecret},
	}

	// 1. Initialize PostgreSQL Database connection
	dbConnStr := os.Getenv("DATABASE_URL")
	if dbConnStr == "" {
		dbConnStr = "postgres://postgres:postgres@localhost:5431/syncal?sslmode=disable"
	}
	appDB, err := db.InitDB(dbConnStr)
	if err != nil {
		log.Printf("Warning: Failed to connect to PostgreSQL at %s: %v. Running in local mock DB mode.", dbConnStr, err)
	}

	if appDB != nil {
		migrationsDir := os.Getenv("MIGRATIONS_DIR")
		if migrationsDir == "" {
			migrationsDir = "migrations"
		}
		if err := db.RunMigrations(appDB, migrationsDir); err != nil {
			log.Fatalf("Failed to run migrations: %v", err)
		}
		log.Println("Database migrations applied successfully.")

		// SEC-5 FIX: encrypt any existing plaintext signing secrets left over from
		// before migration 000024. This is idempotent — rows that already have
		// encrypted_signing_secret set are skipped by the WHERE clause.
		migrateWebhookSigningSecrets(appDB)
	}

	// 2. Initialize Redis Client
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		redisAddr = "localhost:6379"
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:         redisAddr,
		DialTimeout:  5 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
		PoolSize:     20,
		MinIdleConns: 5,                // keep connections warm — prevents the 5-min idle-timeout reconnect race
		IdleTimeout:  30 * time.Minute, // well beyond any session activity window
	})

	// 3. Initialize Cadence client (nil-safe: disabled when CADENCE_SERVICE_ADDR is unset)
	cadenceClient := buildCadenceClient(cfg)

	// 4. Auto re-register provider webhooks on startup when WEBHOOK_BASE_URL is a
	//    publicly reachable URL (non-localhost).  Every `make start-backend` with a
	//    new tunnel URL (localtunnel, ngrok) would otherwise leave all calendars
	//    pointing at the old URL until the 36-hour renewal fires.
	//
	//    We terminate the running CalendarSyncWorkflow for each active calendar and
	//    start a fresh one so RegisterWebhookActivity executes with the current URL.
	go func() {
		webhookBase := os.Getenv("WEBHOOK_BASE_URL")
		if webhookBase == "" || strings.Contains(webhookBase, "localhost") || strings.Contains(webhookBase, "127.0.0.1") {
			log.Printf("api: startup webhook re-registration skipped (WEBHOOK_BASE_URL=%q is localhost or unset)", webhookBase)
			return
		}
		if cadenceClient == nil {
			log.Printf("api: startup webhook re-registration skipped (Cadence unavailable)")
			return
		}
		if appDB == nil {
			return
		}

		// Distributed lock: only one pod may run re-registration per boot cycle.
		// The lock TTL (90s) covers the full re-registration loop. Other pods that
		// start concurrently (e.g. during a rolling deploy) will skip silently.
		lockKey := "syncal:startup-reregister"
		lockID := fmt.Sprintf("%d", time.Now().UnixNano())
		acquired, lockErr := locks.AcquireLock(context.Background(), rdb, lockKey, lockID, 90*time.Second)
		if lockErr != nil || !acquired {
			log.Printf("api: startup webhook re-registration skipped (another pod holds the lock)")
			return
		}
		defer locks.ReleaseLock(context.Background(), rdb, lockKey, lockID)

		// Wait briefly for the DB to be fully ready before querying.
		time.Sleep(2 * time.Second)

		rows, err := appDB.Query(`
			SELECT c.id FROM calendars c
			JOIN accounts a ON c.account_id = a.id
			WHERE a.provider IN ('google','outlook')
			  AND c.sync_direction != 'inbound'
		`)
		if err != nil {
			log.Printf("api: startup re-registration: failed to query calendars: %v", err)
			return
		}
		defer rows.Close()

		var calendarIDs []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				calendarIDs = append(calendarIDs, id)
			}
		}

		if len(calendarIDs) == 0 {
			log.Printf("api: startup webhook re-registration: no active calendars to re-register")
			return
		}

		log.Printf("api: startup webhook re-registration: re-registering %d calendar(s) with WEBHOOK_BASE_URL=%s",
			len(calendarIDs), webhookBase)

		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		for _, calID := range calendarIDs {
			wfID := "calendar-sync-" + calID
			if termErr := cadenceClient.TerminateWorkflow(ctx, wfID, "", "startup re-registration: WEBHOOK_BASE_URL changed", nil); termErr != nil {
				log.Printf("api: startup re-registration: terminate %s: %v (may already be stopped)", wfID, termErr)
			}
			bootCalendarWorkflows(cadenceClient, cfg.CadenceTaskList, calID)
			log.Printf("api: startup re-registration: calendar=%s re-queued", calID)
		}

		log.Printf("api: startup webhook re-registration complete (%d calendars)", len(calendarIDs))
	}()

	// Boot the retention-cleanup cron workflow (idempotent — AlreadyStarted is ignored).
	// Cadence re-runs it daily automatically via CronSchedule; no K8s CronJob needed.
	if cadenceClient != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err := cadenceClient.StartWorkflow(ctx, cadenceclient.StartWorkflowOptions{
			ID:                           "retention-cleanup",
			TaskList:                     cfg.CadenceTaskList,
			CronSchedule:                 "0 0 * * *",
			ExecutionStartToCloseTimeout: 15 * time.Minute,
		}, workflows.RetentionCleanupWorkflow)
		cancel()
		if err != nil && !isAlreadyStarted(err) {
			log.Printf("api: failed to start RetentionCleanupWorkflow: %v", err)
		} else {
			log.Println("api: RetentionCleanupWorkflow scheduled (daily at 00:00 UTC)")
		}
	}

	// NEW-1 FIX: background goroutine that retries failed tenant webhook deliveries.
	// RetryPendingDeliveries is safe to run on every pod — the UPDATE+WHERE clause
	// in the function claims rows atomically so concurrent pods don't double-fire.
	if appDB != nil {
		go func() {
			ticker := time.NewTicker(60 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				webhooks.RetryPendingDeliveries(sqlDB(appDB))
			}
		}()
		log.Println("api: webhook retry worker started (60s interval)")
	}

	gin.SetMode(gin.ReleaseMode)
	r := gin.Default()

	// CORS Middleware
	r.Use(func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With, X-API-Key")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, DELETE")
		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}
		c.Next()
	})

	// Global Health check
	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "healthy"})
	})

	// ----------------------------------------------------
	// PROVIDER WEBHOOK INGRESS
	// These routes mirror cmd/ingress/main.go so the API server can receive
	// provider notifications when a single public URL tunnels to this port.
	// ----------------------------------------------------

	// Google push notifications — acknowledge sync setup events, then enqueue.
	r.POST("/v1/webhooks/google", func(c *gin.Context) {
		channelID := c.GetHeader("X-Goog-Channel-ID")
		resourceState := c.GetHeader("X-Goog-Resource-State")
		channelToken := c.GetHeader("X-Goog-Channel-Token")

		if channelID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "missing Google channel headers"})
			return
		}
		if resourceState == "sync" {
			c.String(http.StatusOK, "sync acknowledged")
			return
		}

		// Resolve the internal calendar ID from the channelID sent by Google.
		// Channel IDs are formatted as base64url(providerCalendarID)-{hex-nonce} by
		// googleChannelID(). Three lookup tiers handle all known variants:
		//
		//  1. Exact webhook_channel_id match — normal path for active registrations.
		//  2. Fallback by decoded providerCalendarID — handles stale/orphaned channels
		//     from previous registrations (different nonce) and old channels that were
		//     registered without a nonce suffix (pre-nonce format).
		//  3. Legacy: old code stored the internal UUID as the channelID directly.
		var internalCalendarID, storedToken string
		if appDB != nil {
			// Tier 1: exact channel ID match.
			err := sqlDB(appDB).QueryRowContext(c.Request.Context(),
				`SELECT id, COALESCE(webhook_channel_token,'') FROM calendars WHERE webhook_channel_id = $1 LIMIT 1`,
				channelID,
			).Scan(&internalCalendarID, &storedToken)

			// Tier 2: decode providerCalendarID from channel ID and look up by it.
			// channelID = base64url(provCalID) or base64url(provCalID)-{nonce}.
			if err != nil || internalCalendarID == "" {
				b64Part := strings.SplitN(channelID, "-", 2)[0]
				if decoded, decErr := base64.URLEncoding.DecodeString(b64Part); decErr == nil && len(decoded) > 0 {
					_ = sqlDB(appDB).QueryRowContext(c.Request.Context(),
						`SELECT id, COALESCE(webhook_channel_token,'')
						 FROM calendars
						 WHERE provider_calendar_id = $1
						 ORDER BY updated_at DESC
						 LIMIT 1`,
						string(decoded),
					).Scan(&internalCalendarID, &storedToken)
				}
			}

			// Tier 3: legacy — old records used the internal UUID as channelID directly.
			if internalCalendarID == "" {
				_ = sqlDB(appDB).QueryRowContext(c.Request.Context(),
					`SELECT id, COALESCE(webhook_channel_token,'') FROM calendars WHERE id::text = $1 LIMIT 1`,
					channelID,
				).Scan(&internalCalendarID, &storedToken)
			}
		}

		if channelToken != "" && storedToken != "" && storedToken != channelToken {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}

		// Use the resolved internal calendar ID for Kafka routing (the workflow is keyed on it).
		kafkaCalendarID := internalCalendarID
		if kafkaCalendarID == "" {
			kafkaCalendarID = channelID // fallback so the notification is still enqueued
		}

		var tenantID, email string
		if appDB != nil && internalCalendarID != "" {
			_ = sqlDB(appDB).QueryRowContext(c.Request.Context(),
				`SELECT a.tenant_id, a.email FROM calendars c JOIN accounts a ON c.account_id = a.id WHERE c.id = $1`,
				internalCalendarID,
			).Scan(&tenantID, &email)
		}
		if err := queue.PublishWebhookToKafka(c.Request.Context(), rdb, queue.WebhookNotification{
			CalendarID: kafkaCalendarID, Provider: "google",
			TenantID: tenantID, Email: email,
		}); err != nil {
			log.Printf("api: google webhook publish failed: %v", err)
		}
		c.String(http.StatusOK, "received")
	})

	// Microsoft Graph (Outlook) notifications.
	// On subscription creation Graph sends a validation request with ?validationToken=...
	// that must be echoed back as plain text with 200 OK before the subscription is accepted.
	r.POST("/v1/webhooks/outlook", func(c *gin.Context) {
		if token := c.Query("validationToken"); token != "" {
			c.Header("Content-Type", "text/plain")
			c.String(http.StatusOK, token)
			return
		}

		var payload struct {
			Value []struct {
				SubscriptionId string `json:"subscriptionId"`
				ClientState    string `json:"clientState"`
			} `json:"value"`
		}
		if err := c.ShouldBindJSON(&payload); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid payload"})
			return
		}

		for _, item := range payload.Value {
			var calendarID, storedToken string
			if appDB != nil {
				_ = sqlDB(appDB).QueryRowContext(c.Request.Context(),
					`SELECT id, webhook_channel_token FROM calendars WHERE subscription_id = $1`,
					item.SubscriptionId,
				).Scan(&calendarID, &storedToken)
			}
			if calendarID == "" {
				continue
			}
			if storedToken != "" && storedToken != item.ClientState {
				log.Printf("api: outlook webhook clientState mismatch for subscription %s", item.SubscriptionId)
				continue
			}

			var tenantID, email string
			if appDB != nil {
				_ = sqlDB(appDB).QueryRowContext(c.Request.Context(),
					`SELECT a.tenant_id, a.email FROM calendars c JOIN accounts a ON c.account_id = a.id WHERE c.id = $1`,
					calendarID,
				).Scan(&tenantID, &email)
			}
			if err := queue.PublishWebhookToKafka(c.Request.Context(), rdb, queue.WebhookNotification{
				CalendarID: calendarID, Provider: "outlook",
				TenantID: tenantID, Email: email,
			}); err != nil {
				log.Printf("api: outlook webhook publish failed: %v", err)
			}
		}
		c.Status(http.StatusAccepted)
	})

	// ----------------------------------------------------
	// B2B ADMINISTRATIVE ENDPOINTS
	// ----------------------------------------------------

	// Register a new Tenant
	r.POST("/v1/tenants", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		if appDB == nil {
			c.JSON(http.StatusOK, gin.H{"id": uuid.New().String(), "name": "Mock Tenant (No DB)"})
			return
		}

		var req struct {
			Name       string `json:"name" binding:"required"`
			CompanyURL string `json:"company_url"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		tenantID := uuid.New().String()
		var createdAt time.Time
		err = appDB.QueryRow(
			"INSERT INTO tenants (id, name, company_url) VALUES ($1, $2, $3) RETURNING created_at",
			tenantID, req.Name, req.CompanyURL,
		).Scan(&createdAt)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusCreated, gin.H{
			"id":         tenantID,
			"name":       req.Name,
			"companyUrl": req.CompanyURL,
			"status":     "active",
			"createdAt":  createdAt.Format(time.RFC3339),
		})
	})

	// Get all Tenants
	r.GET("/v1/tenants", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		rows, err := appDB.Query("SELECT id, name, company_url, status, created_at, default_sync_strategy FROM tenants ORDER BY created_at DESC")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		tenants := make([]map[string]interface{}, 0)
		for rows.Next() {
			var id, name, status, defaultStrategy string
			var companyUrl sql.NullString
			var createdAt time.Time
			if err := rows.Scan(&id, &name, &companyUrl, &status, &createdAt, &defaultStrategy); err == nil {
				tenants = append(tenants, map[string]interface{}{
					"id":                    id,
					"name":                  name,
					"companyUrl":            companyUrl.String,
					"status":                status,
					"createdAt":             createdAt.Format(time.RFC3339),
					"default_sync_strategy": defaultStrategy,
				})
			}
		}
		c.JSON(http.StatusOK, tenants)
	})

	r.PATCH("/v1/tenants/:id", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		tenantID := c.Param("id")
		if appDB == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		var body struct {
			Name       string `json:"name"`
			CompanyURL string `json:"company_url"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		_, err := appDB.Exec(
			`UPDATE tenants SET name=$1, company_url=$2, updated_at=NOW() WHERE id=$3`,
			body.Name, body.CompanyURL, tenantID,
		)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"id": tenantID, "name": body.Name, "company_url": body.CompanyURL})
	})

	r.DELETE("/v1/tenants/:id", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		tenantID := c.Param("id")
		if appDB == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		_, err := appDB.Exec(`DELETE FROM tenants WHERE id=$1`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.Status(http.StatusNoContent)
	})

	// Generate a new Tenant API Key
	// Query param: ?environment=test|live  (default: live)
	r.POST("/v1/tenants/:id/keys", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		tenantID := c.Param("id")

		environment := c.DefaultQuery("environment", "live")
		if environment != "test" && environment != "live" {
			environment = "live"
		}

		prefixBytes := make([]byte, 3)
		secretBytes := make([]byte, 16)
		_, _ = io.ReadFull(rand.Reader, prefixBytes)
		_, _ = io.ReadFull(rand.Reader, secretBytes)

		var prefix, keyName string
		if environment == "test" {
			// key_prefix is VARCHAR(32); "cs_test_" (8) + 6 = 14 chars
			prefix = fmt.Sprintf("cs_test_%s", hex.EncodeToString(prefixBytes))
			keyName = "Test API Key"
		} else {
			// key_prefix is VARCHAR(32); "cs_live_" (8) + 6 = 14 chars
			prefix = fmt.Sprintf("cs_live_%s", hex.EncodeToString(prefixBytes))
			keyName = "Production API Key"
		}
		secretToken := hex.EncodeToString(secretBytes)
		plaintextKey := fmt.Sprintf("%s.%s", prefix, secretToken)

		hashed := auth.EncryptHashedKey(secretToken)

		if appDB != nil {
			_, err = appDB.Exec(`
				INSERT INTO tenant_api_keys (tenant_id, key_prefix, hashed_key, name, environment)
				VALUES ($1, $2, $3, $4, $5)
			`, tenantID, prefix, hashed, keyName, environment)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}

		c.JSON(http.StatusCreated, gin.H{"api_key": plaintextKey, "environment": environment})
	})

	// Get all Accounts for a Tenant (includes primary calendar ID for force-sync)
	r.GET("/v1/tenants/:id/accounts", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		tenantID := c.Param("id")
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		rows, err := appDB.Query(`
			SELECT
			    a.id, a.entity_id, a.provider, a.email, a.status, a.updated_at,
			    COALESCE(a.sync_strategy, t.default_sync_strategy, 'fcfs') AS resolved_strategy,
			    COALESCE(
			        json_agg(
			            json_build_object(
			                'id',                 c.id::text,
			                'name',               c.name,
			                'sync_direction',     c.sync_direction,
			                'is_primary',         c.is_primary,
			                'is_read_only',       c.is_read_only,
			                'conflict_count',     c.conflict_count,
			                'bootstrapped',       c.bootstrapped,
			                'last_inbound_sync',  (
			                    SELECT MAX(sl.created_at)
			                    FROM sync_logs sl
			                    WHERE sl.calendar_id = c.id
			                      AND sl.sync_type != 'outbound'
			                      AND sl.status = 'success'
			                ),
			                'last_outbound_sync', (
			                    SELECT MAX(sl.created_at)
			                    FROM sync_logs sl
			                    WHERE sl.calendar_id = c.id
			                      AND sl.sync_type = 'outbound'
			                      AND sl.status = 'success'
			                )
			            ) ORDER BY c.is_primary DESC, c.name
			        ) FILTER (WHERE c.id IS NOT NULL),
			        '[]'::json
			    ) AS calendars,
			    COALESCE(
			        (SELECT COUNT(*) FROM sync_logs sl
			         JOIN calendars c2 ON sl.calendar_id = c2.id
			         WHERE c2.account_id = a.id
			         AND sl.created_at > NOW() - INTERVAL '24 hours'),
			        0
			    ) AS syncs_24h
			FROM accounts a
			JOIN tenants t ON t.id = a.tenant_id
			LEFT JOIN calendars c ON c.account_id = a.id
			WHERE a.tenant_id = $1
			GROUP BY a.id, a.entity_id, a.provider, a.email, a.status, a.updated_at, t.default_sync_strategy
			ORDER BY a.updated_at DESC
		`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var accounts []map[string]any
		for rows.Next() {
			var id, entityID, provider, email, status, resolvedStrategy string
			var updatedAt time.Time
			var calendarsJSON []byte
			var syncs24h int64
			if err := rows.Scan(&id, &entityID, &provider, &email, &status, &updatedAt, &resolvedStrategy, &calendarsJSON, &syncs24h); err != nil {
				continue
			}
			var rawCals []map[string]any
			if err := json.Unmarshal(calendarsJSON, &rawCals); err != nil {
				rawCals = []map[string]any{}
			}
			// Inject per-calendar outbound and inbound queue depths from Redis.
			// Use a single pipeline instead of 2×N sequential GET calls.
			cals := make([]map[string]any, 0, len(rawCals))
			if rdb != nil && len(rawCals) > 0 {
				pipe := rdb.Pipeline()
				qCmds  := make([]*redis.StringCmd, len(rawCals))
				ibCmds := make([]*redis.StringCmd, len(rawCals))
				for i, cal := range rawCals {
					calID, _ := cal["id"].(string)
					qCmds[i]  = pipe.Get(c.Request.Context(), fmt.Sprintf("queue_depth:%s:%s:%s:%s", tenantID, provider, email, calID))
					ibCmds[i] = pipe.Get(c.Request.Context(), fmt.Sprintf("ib_depth:%s:%s:%s:%s",    tenantID, provider, email, calID))
				}
				pipe.Exec(c.Request.Context()) //nolint:errcheck
				for i, cal := range rawCals {
					var qd, ibd int64
					if v, err := qCmds[i].Int64();  err == nil && v > 0 { qd  = v }
					if v, err := ibCmds[i].Int64(); err == nil && v > 0 { ibd = v }
					cal["queue_depth"]         = qd
					cal["inbound_queue_depth"] = ibd
					cals = append(cals, cal)
				}
			} else {
				for _, cal := range rawCals {
					cal["queue_depth"]         = 0
					cal["inbound_queue_depth"] = 0
					cals = append(cals, cal)
				}
			}
			syncRate := float64(syncs24h) / 24.0
			accounts = append(accounts, map[string]any{
				"id":            id,
				"email":         email,
				"entity_id":     entityID,
				"provider":      provider,
				"status":        status,
				"lastSync":      updatedAt.Format(time.RFC3339),
				"sync_strategy": resolvedStrategy,
				"sync_rate":     syncRate,
				"calendars":     cals,
			})
		}
		if accounts == nil {
			accounts = []map[string]any{}
		}
		c.JSON(http.StatusOK, accounts)
	})

	// Update per-account sync strategy override
	r.PATCH("/v1/accounts/:id/sync-strategy", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		accountID := c.Param("id")
		var req struct {
			Strategy string `json:"sync_strategy" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		valid := map[string]bool{"fcfs": true, "round_robin": true}
		if !valid[req.Strategy] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "sync_strategy must be fcfs or round_robin"})
			return
		}
		if appDB != nil {
			_, _ = appDB.ExecContext(c.Request.Context(),
				`UPDATE accounts SET sync_strategy = $1, updated_at = NOW() WHERE id = $2`,
				req.Strategy, accountID)
		}
		c.JSON(http.StatusOK, gin.H{"status": "updated", "sync_strategy": req.Strategy})
	})

	// Update tenant default sync strategy
	r.PATCH("/v1/tenants/:id/sync-strategy", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		tenantID := c.Param("id")
		var req struct {
			Strategy string `json:"default_sync_strategy" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		valid := map[string]bool{"fcfs": true, "round_robin": true}
		if !valid[req.Strategy] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "strategy must be fcfs or round_robin"})
			return
		}
		if appDB != nil {
			_, _ = appDB.ExecContext(c.Request.Context(),
				`UPDATE tenants SET default_sync_strategy = $1, updated_at = NOW() WHERE id = $2`,
				req.Strategy, tenantID)
		}
		c.JSON(http.StatusOK, gin.H{"status": "updated", "default_sync_strategy": req.Strategy})
	})

	// Delete a tracked calendar — stops the provider webhook watch before removing the row.
	r.DELETE("/v1/calendars/:id", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		calendarID := c.Param("id")

		if appDB != nil {
			// Load everything needed for provider webhook teardown before deleting.
			var provider, providerCalendarID string
			var accountID, tenantIDStr string
			var channelID, resourceID, subscriptionID sql.NullString
			var encCreds []byte

			err := appDB.QueryRowContext(c.Request.Context(), `
				SELECT a.provider, c.provider_calendar_id, a.id, COALESCE(a.tenant_id::text,''),
				       a.encrypted_credentials,
				       c.webhook_channel_id, c.webhook_resource_id, c.subscription_id
				FROM calendars c
				JOIN accounts a ON c.account_id = a.id
				WHERE c.id = $1
			`, calendarID).Scan(
				&provider, &providerCalendarID, &accountID, &tenantIDStr,
				&encCreds,
				&channelID, &resourceID, &subscriptionID,
			)

			if err == nil {
				// Delete the calendar row first so that concurrent DELETE requests for the
				// same calendar ID can't each load the channel data and each fire a stop call.
				res, dbErr := appDB.ExecContext(c.Request.Context(),
					`DELETE FROM calendars WHERE id = $1`, calendarID)
				deleted, _ := res.RowsAffected()

				// Best-effort: stop the provider webhook only if this request won the delete race.
				if dbErr == nil && deleted > 0 {
					go func() {
						ctx := context.Background()
						creds, err := auth.ResolveOAuthCredentials(sqlDB(appDB), rdb, tenantIDStr, provider, platformDefaults)
						if err != nil {
							log.Printf("calendar disconnect: failed to resolve credentials for %s: %v", calendarID[:8], err)
							return
						}
						refreshTokenBytes, err := auth.Decrypt(encCreds, auth.MasterKeySeed)
						if err != nil {
							log.Printf("calendar disconnect: failed to decrypt credentials for %s: %v", calendarID[:8], err)
							return
						}

						switch provider {
						case "google":
							if !channelID.Valid || !resourceID.Valid {
								return
							}
							tokenResp, err := providers.RefreshGoogleAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes))
							if err != nil {
								log.Printf("calendar disconnect: google token refresh failed for %s: %v", calendarID[:8], err)
								return
							}
							if err := providers.NewGoogleClient(tokenResp.AccessToken).StopWatchChannel(ctx, channelID.String, resourceID.String); err != nil {
								log.Printf("calendar disconnect: google StopWatchChannel failed for %s: %v", calendarID[:8], err)
							} else {
								log.Printf("calendar disconnect: stopped Google watch channel for calendar %s", calendarID[:8])
							}

						case "outlook":
							if !subscriptionID.Valid {
								return
							}
							tokenResp, err := providers.RefreshOutlookAccessToken(ctx, creds.ClientID, creds.ClientSecret, string(refreshTokenBytes), "common")
							if err != nil {
								log.Printf("calendar disconnect: outlook token refresh failed for %s: %v", calendarID[:8], err)
								return
							}
							if err := providers.NewOutlookClient(tokenResp.AccessToken).DeleteSubscription(ctx, subscriptionID.String); err != nil {
								log.Printf("calendar disconnect: outlook DeleteSubscription failed for %s: %v", calendarID[:8], err)
							} else {
								log.Printf("calendar disconnect: deleted Outlook subscription for calendar %s", calendarID[:8])
							}
						}
					}()
				}
			} else {
				_, _ = appDB.ExecContext(c.Request.Context(),
					`DELETE FROM calendars WHERE id = $1`, calendarID)
			}
		}
		c.JSON(http.StatusOK, gin.H{"status": "deleted", "calendar_id": calendarID})
	})

	// Update the sync direction of a calendar (inbound / outbound / both / none)
	r.PATCH("/v1/calendars/:id/direction", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		calendarID := c.Param("id")
		var req struct {
			Direction string `json:"sync_direction" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		valid := map[string]bool{"inbound": true, "outbound": true, "both": true, "none": true}
		if !valid[req.Direction] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "sync_direction must be inbound, outbound, both, or none"})
			return
		}
		if appDB == nil {
			c.JSON(http.StatusOK, gin.H{"status": "updated"})
			return
		}
		_, err := appDB.ExecContext(c.Request.Context(),
			`UPDATE calendars SET sync_direction = $1, updated_at = NOW() WHERE id = $2`,
			req.Direction, calendarID,
		)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "updated", "sync_direction": req.Direction})
	})

	// List available (provider-side) calendars for a connected account so the user can
	// pick additional ones to sync. Returns calendars not yet tracked in our DB.
	r.GET("/v1/accounts/:id/calendars/available", connectOrAdminMiddleware(rdb), requirePermIfAdmin(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		accountID := c.Param("id")
		// Connect-token path: the token is scoped to a single account; reject mismatches.
		if ctAcct := c.GetString("connect_account_id"); ctAcct != "" && ctAcct != accountID {
			c.JSON(http.StatusForbidden, gin.H{"error": "connect token not valid for this account"})
			return
		}
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}

		var tenantID, provider, email, encryptedCreds string
		err := appDB.QueryRowContext(c.Request.Context(),
			`SELECT tenant_id, provider, email, encrypted_credentials FROM accounts WHERE id = $1`,
			accountID,
		).Scan(&tenantID, &provider, &email, &encryptedCreds)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "account not found"})
			return
		}

		// Fetch IDs + sync preferences of calendars we already track for this account.
		type trackedInfo struct {
			syncalID      string
			syncDirection string
		}
		tracked := map[string]trackedInfo{}
		tRows, _ := appDB.QueryContext(c.Request.Context(),
			`SELECT provider_calendar_id, id, sync_direction FROM calendars WHERE account_id = $1`, accountID)
		if tRows != nil {
			defer tRows.Close()
			for tRows.Next() {
				var pid, sid, dir string
				if tRows.Scan(&pid, &sid, &dir) == nil {
					tracked[pid] = trackedInfo{syncalID: sid, syncDirection: dir}
				}
			}
		}

		refreshToken, err := auth.Decrypt([]byte(encryptedCreds), auth.MasterKeySeed)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to decrypt credentials"})
			return
		}

		type AvailableCalendar struct {
			ID            string `json:"id"`               // provider-native calendar ID
			Name          string `json:"name"`
			Primary       bool   `json:"primary"`
			CanEdit       bool   `json:"can_edit"`
			Tracked       bool   `json:"tracked"`
			SyncalID      string `json:"syncal_id,omitempty"`       // SynCal UUID (set when tracked)
			SyncDirection string `json:"sync_direction,omitempty"`  // current direction (set when tracked)
		}

		var available []AvailableCalendar

		switch provider {
		case "google":
			creds, err := auth.ResolveOAuthCredentials(sqlDB(appDB), rdb, tenantID, "google", platformDefaults)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "oauth credentials unavailable"})
				return
			}
			tok, err := providers.RefreshGoogleAccessToken(c.Request.Context(), creds.ClientID, creds.ClientSecret, string(refreshToken))
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": "token refresh failed: " + err.Error()})
				return
			}
			gc := providers.NewGoogleClient(tok.AccessToken)
			cals, err := gc.ListCalendars(c.Request.Context())
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": "failed to list calendars: " + err.Error()})
				return
			}
			for _, cal := range cals {
				info := tracked[cal.ID]
				available = append(available, AvailableCalendar{
					ID: cal.ID, Name: cal.Summary,
					Primary: cal.Primary, CanEdit: cal.AccessRole == "owner" || cal.AccessRole == "writer",
					Tracked: info.syncalID != "", SyncalID: info.syncalID, SyncDirection: info.syncDirection,
				})
			}
		case "outlook":
			creds, err := auth.ResolveOAuthCredentials(sqlDB(appDB), rdb, tenantID, "outlook", platformDefaults)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "oauth credentials unavailable"})
				return
			}
			tok, err := providers.RefreshOutlookAccessToken(c.Request.Context(), creds.ClientID, creds.ClientSecret, string(refreshToken), "common")
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": "token refresh failed: " + err.Error()})
				return
			}
			oc := providers.NewOutlookClient(tok.AccessToken)
			cals, err := oc.ListCalendars(c.Request.Context())
			if err != nil {
				c.JSON(http.StatusBadGateway, gin.H{"error": "failed to list calendars: " + err.Error()})
				return
			}
			for _, cal := range cals {
				info := tracked[cal.ID]
				available = append(available, AvailableCalendar{
					ID: cal.ID, Name: cal.Name,
					Primary: cal.IsDefaultCalendar, CanEdit: cal.CanEdit,
					Tracked: info.syncalID != "", SyncalID: info.syncalID, SyncDirection: info.syncDirection,
				})
			}
		default:
			// CalDAV / iCal: return what we already track
			for pid, info := range tracked {
				available = append(available, AvailableCalendar{
					ID: pid, Name: pid, Tracked: true,
					SyncalID: info.syncalID, SyncDirection: info.syncDirection,
				})
			}
		}

		if available == nil {
			available = []AvailableCalendar{}
		}
		c.JSON(http.StatusOK, available)
	})

	// Add a provider calendar to an account for syncing.
	r.POST("/v1/accounts/:id/calendars", connectOrAdminMiddleware(rdb), requirePermIfAdmin(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		accountID := c.Param("id")
		// Connect-token path: enforce account scope.
		if ctAcct := c.GetString("connect_account_id"); ctAcct != "" && ctAcct != accountID {
			c.JSON(http.StatusForbidden, gin.H{"error": "connect token not valid for this account"})
			return
		}
		var req struct {
			ProviderCalendarID string `json:"provider_calendar_id" binding:"required"`
			Name               string `json:"name"`
			SyncDirection      string `json:"sync_direction"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if req.SyncDirection == "" {
			req.SyncDirection = "both"
		}
		calName := req.Name
		if calName == "" {
			calName = req.ProviderCalendarID
		}

		if appDB == nil {
			c.JSON(http.StatusCreated, gin.H{"status": "added"})
			return
		}

		// Verify account exists
		var tenantID, provider, email string
		if err := appDB.QueryRowContext(c.Request.Context(),
			`SELECT tenant_id, provider, email FROM accounts WHERE id = $1`, accountID,
		).Scan(&tenantID, &provider, &email); err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "account not found"})
			return
		}

		// Use QueryRowContext so the RETURNING clause actually gives us the canonical ID
		// (important when the calendar already exists and we get back the existing UUID).
		calendarID := uuid.New().String()
		err := appDB.QueryRowContext(c.Request.Context(), `
			INSERT INTO calendars (id, account_id, provider_calendar_id, name, is_primary, sync_direction)
			VALUES ($1, $2, $3, $4, FALSE, $5)
			ON CONFLICT (account_id, provider_calendar_id) DO UPDATE SET
				name = EXCLUDED.name, sync_direction = EXCLUDED.sync_direction, updated_at = NOW()
			RETURNING id
		`, calendarID, accountID, req.ProviderCalendarID, calName, req.SyncDirection).Scan(&calendarID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		// Boot the durable sync workflow first, then publish the initial signal.
		// Running synchronously ensures the workflow exists before the Kafka consumer
		// can process the notification — avoids EntityNotExistsError race on first sync.
		bootCalendarWorkflows(cadenceClient, cfg.CadenceTaskList, calendarID)

		_ = queue.PublishWebhookToKafka(c.Request.Context(), rdb, queue.WebhookNotification{
			CalendarID: calendarID, Provider: provider,
			TenantID: tenantID, Email: email,
		})

		c.JSON(http.StatusCreated, gin.H{
			"status":        "added",
			"calendar_id":   calendarID,
			"sync_direction": req.SyncDirection,
		})
	})

	// Disconnect (delete) a calendar account for a tenant
	r.DELETE("/v1/tenants/:id/accounts/:accountId", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		tenantID   := c.Param("id")
		accountID  := c.Param("accountId")

		if appDB == nil {
			c.JSON(http.StatusOK, gin.H{"status": "disconnected"})
			return
		}

		// Verify the account belongs to the tenant before deleting
		var exists bool
		err := appDB.QueryRowContext(c.Request.Context(),
			`SELECT EXISTS(SELECT 1 FROM accounts WHERE id=$1 AND tenant_id=$2)`,
			accountID, tenantID,
		).Scan(&exists)
		if err != nil || !exists {
			c.JSON(http.StatusNotFound, gin.H{"error": "account not found"})
			return
		}

		// Cascading deletes on calendars → events → attendees are handled by FK ON DELETE CASCADE.
		_, err = appDB.ExecContext(c.Request.Context(),
			`DELETE FROM accounts WHERE id=$1 AND tenant_id=$2`,
			accountID, tenantID,
		)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, gin.H{"status": "disconnected", "account_id": accountID})
	})

	// Configure Bring-Your-Own OAuth Credentials for a Tenant
	r.POST("/v1/tenants/:id/oauth-configs", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "providers"), func(c *gin.Context) {
		tenantID := c.Param("id")
		var req struct {
			Provider     string `json:"provider" binding:"required"` // google | outlook
			ClientID     string `json:"client_id" binding:"required"`
			ClientSecret string `json:"client_secret" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		// Encrypt the Client Secret using KEK Master Key Seed
		encryptedSecret, err := auth.Encrypt([]byte(req.ClientSecret), auth.MasterKeySeed)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to encrypt credentials"})
			return
		}

		if appDB != nil {
			query := `
				INSERT INTO tenant_oauth_configs (tenant_id, provider, client_id, encrypted_client_secret, kms_key_version)
				VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (tenant_id, provider) DO UPDATE SET
					client_id = EXCLUDED.client_id,
					encrypted_client_secret = EXCLUDED.encrypted_client_secret,
					updated_at = NOW()
			`
			_, err = appDB.Exec(query, tenantID, req.Provider, req.ClientID, encryptedSecret, "v1")
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}

		c.JSON(http.StatusOK, gin.H{"status": "configured", "provider": req.Provider})
	})

	// Register a CalDAV account for an end user
	r.POST("/v1/caldav/connect", func(c *gin.Context) {
		var req struct {
			TenantID string `json:"tenant_id" binding:"required"`
			EntityID string `json:"entity_id" binding:"required"`
			ServerURL string `json:"server_url" binding:"required"`
			Username  string `json:"username" binding:"required"`
			Password  string `json:"password" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		credsJSON, _ := json.Marshal(map[string]string{
			"server_url": req.ServerURL,
			"username":   req.Username,
			"password":   req.Password,
		})
		encryptedCreds, err := auth.Encrypt(credsJSON, auth.MasterKeySeed)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to encrypt credentials"})
			return
		}

		if err := ratelimit.CheckAccountLimit(sqlDB(appDB), "caldav", req.TenantID); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}

		accountID := uuid.New().String()
		calendarID := uuid.New().String()

		if appDB != nil {
			tx, err := appDB.BeginTx(c.Request.Context(), nil)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			defer tx.Rollback()
			_, err = tx.ExecContext(c.Request.Context(), `
				INSERT INTO accounts (id, tenant_id, entity_id, provider, email, status, encrypted_credentials, kms_key_version)
				VALUES ($1, $2, $3, 'caldav', $4, 'active', $5, 'v1')
				ON CONFLICT (email, provider) DO UPDATE SET
					encrypted_credentials = EXCLUDED.encrypted_credentials, status = 'active', updated_at = NOW()
			`, accountID, req.TenantID, req.EntityID, req.Username, encryptedCreds)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			_, _ = tx.ExecContext(c.Request.Context(), `
				INSERT INTO calendars (id, account_id, provider_calendar_id, name, is_primary)
				VALUES ($1, $2, $3, 'CalDAV Calendar', TRUE)
				ON CONFLICT DO NOTHING
			`, calendarID, accountID, req.ServerURL)
			if err := tx.Commit(); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}

		_ = queue.PublishWebhookToKafka(context.Background(), rdb, queue.WebhookNotification{
			CalendarID: calendarID, Provider: "caldav",
			TenantID: req.TenantID, Email: req.Username, UserID: req.EntityID,
		})
		c.JSON(http.StatusCreated, gin.H{"status": "connected", "account_id": accountID, "calendar_id": calendarID})
	})

	// Register an iCal feed for an end user
	r.POST("/v1/ical/connect", func(c *gin.Context) {
		var req struct {
			TenantID string `json:"tenant_id" binding:"required"`
			EntityID string `json:"entity_id" binding:"required"`
			FeedURL  string `json:"feed_url" binding:"required"`
			Email    string `json:"email"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if req.Email == "" {
			req.Email = req.EntityID
		}

		encryptedCreds, _ := auth.Encrypt([]byte(req.FeedURL), auth.MasterKeySeed)

		if err := ratelimit.CheckAccountLimit(sqlDB(appDB), "ical", req.TenantID); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}

		accountID := uuid.New().String()
		calendarID := uuid.New().String()

		if appDB != nil {
			tx, err := appDB.BeginTx(c.Request.Context(), nil)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			defer tx.Rollback()
			_, err = tx.ExecContext(c.Request.Context(), `
				INSERT INTO accounts (id, tenant_id, entity_id, provider, email, status, encrypted_credentials, kms_key_version)
				VALUES ($1, $2, $3, 'ical', $4, 'active', $5, 'v1')
				ON CONFLICT (email, provider) DO UPDATE SET
					encrypted_credentials = EXCLUDED.encrypted_credentials, status = 'active', updated_at = NOW()
			`, accountID, req.TenantID, req.EntityID, req.Email, encryptedCreds)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			_, _ = tx.ExecContext(c.Request.Context(), `
				INSERT INTO calendars (id, account_id, provider_calendar_id, name, is_primary)
				VALUES ($1, $2, $3, 'iCal Feed', TRUE)
				ON CONFLICT DO NOTHING
			`, calendarID, accountID, req.FeedURL)
			if err := tx.Commit(); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}

		_ = queue.PublishWebhookToKafka(context.Background(), rdb, queue.WebhookNotification{
			CalendarID: calendarID, Provider: "ical",
			TenantID: req.TenantID, Email: req.Email, UserID: req.EntityID,
		})
		c.JSON(http.StatusCreated, gin.H{"status": "connected", "account_id": accountID, "calendar_id": calendarID})
	})

	// ----------------------------------------------------
	// SYSTEM METRICS & DLQ
	// ----------------------------------------------------

	// Get system metrics for SLO dashboard.
	// Optional query param: tenant_id — filters sync counts to that tenant.
	r.GET("/v1/system/metrics", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "sla", "slo"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")

		var activeCalendars, totalCalendars, dlqPending int
		var webhookP95, webhookP99 float64
		var uptime float64 = 100.0 // default: 100% when no syncs have run yet
		var totalSuccessfulSyncs, totalFailedSyncs int
		var inboundSuccess, inboundFailed, outboundSuccess, outboundFailed int

		if appDB != nil {
			db := sqlDB(appDB)

			// Calendar / account counts scoped to tenant when provided.
			if tenantID != "" {
				_ = db.QueryRow(`SELECT COUNT(*) FROM calendars c JOIN accounts a ON c.account_id=a.id WHERE a.tenant_id=$1`, tenantID).Scan(&totalCalendars)
				_ = db.QueryRow(`SELECT COUNT(*) FROM accounts WHERE status='active' AND tenant_id=$1`, tenantID).Scan(&activeCalendars)
				_ = db.QueryRow(`SELECT COUNT(*) FROM dead_letters WHERE status='pending' AND tenant_id=$1`, tenantID).Scan(&dlqPending)
			} else {
				_ = db.QueryRow(`SELECT COUNT(*) FROM calendars`).Scan(&totalCalendars)
				_ = db.QueryRow(`SELECT COUNT(*) FROM accounts WHERE status='active'`).Scan(&activeCalendars)
				_ = db.QueryRow(`SELECT COUNT(*) FROM dead_letters WHERE status='pending'`).Scan(&dlqPending)
			}

			// P95/P99 from sync_logs, last hour, scoped to tenant.
			latencyQ := `
				SELECT
					COALESCE(PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY sl.duration_ms), 0),
					COALESCE(PERCENTILE_CONT(0.99) WITHIN GROUP (ORDER BY sl.duration_ms), 0)
				FROM sync_logs sl
				JOIN calendars c ON sl.calendar_id = c.id
				JOIN accounts  a ON c.account_id   = a.id
				WHERE sl.created_at > NOW() - INTERVAL '1 hour'`
			if tenantID != "" {
				latencyQ += ` AND a.tenant_id = '` + tenantID + `'`
			}
			_ = db.QueryRow(latencyQ).Scan(&webhookP95, &webhookP99)

			// Uptime + successful/failed syncs (24h), scoped to tenant.
			// Inbound sync types: full_sync (initial cache load), webhook (provider push),
			// safety_polling (6-hour fallback timer). Outbound: tenant writes to provider.
			var totalSyncs int
			syncQ := `
				SELECT
					COUNT(*),
					COUNT(*) FILTER (WHERE sl.status = 'failed'),
					COUNT(*) FILTER (WHERE sl.status = 'success'),
					COUNT(*) FILTER (WHERE sl.status = 'success' AND sl.sync_type != 'outbound'),
					COUNT(*) FILTER (WHERE sl.status = 'failed'  AND sl.sync_type != 'outbound'),
					COUNT(*) FILTER (WHERE sl.status = 'success' AND sl.sync_type = 'outbound'),
					COUNT(*) FILTER (WHERE sl.status = 'failed'  AND sl.sync_type = 'outbound')
				FROM sync_logs sl
				JOIN calendars c ON sl.calendar_id = c.id
				JOIN accounts  a ON c.account_id   = a.id
				WHERE sl.created_at > NOW() - INTERVAL '24 hours'`
			if tenantID != "" {
				syncQ += ` AND a.tenant_id = '` + tenantID + `'`
			}
			_ = db.QueryRow(syncQ).Scan(&totalSyncs, &totalFailedSyncs, &totalSuccessfulSyncs,
				&inboundSuccess, &inboundFailed, &outboundSuccess, &outboundFailed)
			if totalSyncs > 0 {
				uptime = (1 - float64(totalFailedSyncs)/float64(totalSyncs)) * 100
			}
		}

		// Kafka inbound consumer lag (webhook topic — offset tracked in worker_offsets)
		kafkaLag := getKafkaConsumerLag(sqlDB(appDB))

		// True outbound queue lag: Kafka HWM − Redis/PostgreSQL committed offset
		outboundLag := getOutboundKafkaLag(rdb, sqlDB(appDB))

		// Scan Redis queue_depth:* (outbound) and ib_depth:* (inbound) keys.
		var maxQueueDepth, activeQueues, totalInboundQueueDepth, totalOutboundQueueDepth int64
		if rdb != nil {
			ctx := c.Request.Context()
			scanKeys := func(pattern string, onVal func(int64)) {
				var cursor uint64
				for {
					keys, next, err := rdb.Scan(ctx, cursor, pattern, 200).Result()
					if err != nil {
						break
					}
					for _, key := range keys {
						val, err := rdb.Get(ctx, key).Int64()
						if err != nil || val <= 0 {
							continue
						}
						onVal(val)
					}
					cursor = next
					if cursor == 0 {
						break
					}
				}
			}
			scanKeys("queue_depth:*", func(val int64) {
				activeQueues++
				totalOutboundQueueDepth += val
				if val > maxQueueDepth {
					maxQueueDepth = val
				}
			})
			scanKeys("ib_depth:*", func(val int64) {
				totalInboundQueueDepth += val
			})
		}

		c.JSON(http.StatusOK, gin.H{
			"webhookP95":               webhookP95,
			"webhookP99":               webhookP99,
			"pendingTasks":             dlqPending,
			"kafkaLag":                 kafkaLag,
			"outboundLag":              outboundLag,
			"dbLatency":                0,
			"activeCalendars":          activeCalendars,
			"totalCalendars":           totalCalendars,
			"uptime":                   uptime,
			"dlqPending":               dlqPending,
			"maxQueueDepth":            maxQueueDepth,
			"activeQueues":             activeQueues,
			"totalInboundQueueDepth":   totalInboundQueueDepth,
			"totalOutboundQueueDepth":  totalOutboundQueueDepth,
			"totalSuccessfulSyncs":     totalSuccessfulSyncs,
			"totalFailedSyncs":         totalFailedSyncs,
			"inboundSyncs": gin.H{
				"success": inboundSuccess,
				"failed":  inboundFailed,
			},
			"outboundSyncs": gin.H{
				"success": outboundSuccess,
				"failed":  outboundFailed,
			},
		})
	})

	// Per-provider sync breakdown for a specific tenant's SLO dashboard
	r.GET("/v1/system/metrics/provider-breakdown", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "slo"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if appDB == nil || tenantID == "" {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		rows, err := appDB.Query(`
			SELECT
				a.provider,
				COUNT(sl.id) AS total_syncs,
				COUNT(sl.id) FILTER (WHERE sl.status = 'success') AS success_count,
				COALESCE(PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY sl.duration_ms), 0) AS p95_ms,
				COUNT(sl.id) FILTER (WHERE sl.error_message LIKE '%429%'
				    OR (a.provider = 'google' AND sl.error_message LIKE '%403%')) AS rate_limit_hits
			FROM sync_logs sl
			JOIN calendars c ON sl.calendar_id = c.id
			JOIN accounts a ON c.account_id = a.id
			WHERE sl.created_at > NOW() - INTERVAL '24 hours'
			  AND a.tenant_id = $1
			GROUP BY a.provider
			ORDER BY total_syncs DESC
		`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var breakdown []gin.H
		for rows.Next() {
			var provider string
			var total, successCount, rateLimitHits int
			var p95 float64
			if err := rows.Scan(&provider, &total, &successCount, &p95, &rateLimitHits); err == nil {
				successRate := 0.0
				if total > 0 {
					successRate = float64(successCount) / float64(total) * 100
				}
				breakdown = append(breakdown, gin.H{
					"provider":     provider,
					"syncs":        total,
					"successRate":  fmt.Sprintf("%.2f%%", successRate),
					"p95":          fmt.Sprintf("%.0fms", p95),
					"rateLimits":   rateLimitHits,
				})
			}
		}
		if breakdown == nil {
			breakdown = []gin.H{}
		}
		c.JSON(http.StatusOK, breakdown)
	})

	// Per-provider status breakdown — success / failed / rate-limited counts.
	// Powers the provider pie charts. Optional ?tenant_id= and ?window=1h|24h|7d.
	r.GET("/v1/system/metrics/provider-status", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "slo"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}

		interval := "24 hours"
		switch c.DefaultQuery("window", "24h") {
		case "1h":
			interval = "1 hour"
		case "7d":
			interval = "7 days"
		}

		q := `
			SELECT
				a.provider,
				COUNT(*) FILTER (WHERE sl.status = 'success') AS success,
				COUNT(*) FILTER (WHERE sl.status = 'failed'
				                  AND (sl.error_message IS NULL
				                       OR (sl.error_message NOT LIKE '%429%'
				                           AND NOT (a.provider = 'google' AND sl.error_message LIKE '%403%')))) AS failed,
				COUNT(*) FILTER (WHERE sl.status = 'failed'
				                  AND (sl.error_message LIKE '%429%'
				                       OR (a.provider = 'google' AND sl.error_message LIKE '%403%'))) AS rate_limited
			FROM sync_logs sl
			JOIN calendars c ON sl.calendar_id = c.id
			JOIN accounts  a ON c.account_id   = a.id
			WHERE sl.created_at > NOW() - INTERVAL '` + interval + `'`
		if tenantID != "" {
			q += ` AND a.tenant_id = '` + tenantID + `'`
		}
		q += ` GROUP BY a.provider ORDER BY COUNT(*) DESC`

		rows, err := appDB.QueryContext(c.Request.Context(), q)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var result []gin.H
		for rows.Next() {
			var provider string
			var success, failed, rateLimited int
			if err := rows.Scan(&provider, &success, &failed, &rateLimited); err == nil {
				result = append(result, gin.H{
					"provider":     provider,
					"success":      success,
					"failed":       failed,
					"rate_limited": rateLimited,
				})
			}
		}
		if result == nil {
			result = []gin.H{}
		}
		c.JSON(http.StatusOK, result)
	})

	// Kafka queue health metrics
	r.GET("/v1/system/metrics/kafka", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "slo"), func(c *gin.Context) {
		lag := getKafkaConsumerLag(sqlDB(appDB))
		c.JSON(http.StatusOK, gin.H{
			"topic":       "webhook-notifications",
			"consumerLag": lag,
		})
	})

	// Rolling-window rate summary — powers SummaryCards (30min / 1hr / 7d / 30d).
	// Optional ?tenant_id= filters to one tenant's calendars.
	r.GET("/v1/system/metrics/rates", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "sla", "slo"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if appDB == nil {
			c.JSON(http.StatusOK, gin.H{})
			return
		}

		type windowResult struct {
			Total      int     `json:"total"`
			Success    int     `json:"success"`
			Failure    int     `json:"failure"`
			SuccessPct float64 `json:"success_pct"`
			FailurePct float64 `json:"failure_pct"`
			P50Ms      float64 `json:"p50_latency_ms"`
			P95Ms      float64 `json:"p95_latency_ms"`
			P99Ms      float64 `json:"p99_latency_ms"`
			Inbound    struct {
				Success int `json:"success"`
				Failed  int `json:"failed"`
			} `json:"inbound"`
			Outbound struct {
				Success int `json:"success"`
				Failed  int `json:"failed"`
			} `json:"outbound"`
		}
		queryWindow := func(interval string) windowResult {
			var wr windowResult
			q := `
				SELECT
					COUNT(*),
					COUNT(*) FILTER (WHERE sl.status = 'success'),
					COUNT(*) FILTER (WHERE sl.status = 'failed'),
					COALESCE(PERCENTILE_CONT(0.50) WITHIN GROUP (ORDER BY sl.duration_ms), 0),
					COALESCE(PERCENTILE_CONT(0.95) WITHIN GROUP (ORDER BY sl.duration_ms), 0),
					COALESCE(PERCENTILE_CONT(0.99) WITHIN GROUP (ORDER BY sl.duration_ms), 0),
					COUNT(*) FILTER (WHERE sl.status = 'success' AND sl.sync_type != 'outbound'),
					COUNT(*) FILTER (WHERE sl.status = 'failed'  AND sl.sync_type != 'outbound'),
					COUNT(*) FILTER (WHERE sl.status = 'success' AND sl.sync_type = 'outbound'),
					COUNT(*) FILTER (WHERE sl.status = 'failed'  AND sl.sync_type = 'outbound')
				FROM sync_logs sl
				JOIN calendars c ON sl.calendar_id = c.id
				JOIN accounts a ON c.account_id = a.id
				WHERE sl.created_at > NOW() - INTERVAL '` + interval + `'`
			if tenantID != "" {
				q += ` AND a.tenant_id = '` + tenantID + `'`
			}
			_ = sqlDB(appDB).QueryRow(q).Scan(
				&wr.Total, &wr.Success, &wr.Failure, &wr.P50Ms, &wr.P95Ms, &wr.P99Ms,
				&wr.Inbound.Success, &wr.Inbound.Failed,
				&wr.Outbound.Success, &wr.Outbound.Failed,
			)
			if wr.Total > 0 {
				wr.SuccessPct = float64(wr.Success) / float64(wr.Total) * 100
				wr.FailurePct = float64(wr.Failure) / float64(wr.Total) * 100
			}
			return wr
		}

		c.JSON(http.StatusOK, gin.H{
			"rates_30min": queryWindow("30 minutes"),
			"rates_1hr":   queryWindow("1 hour"),
			"rates_24h":   queryWindow("24 hours"),
			"rates_7d":    queryWindow("7 days"),
			"rates_30d":   queryWindow("30 days"),
		})
	})

	// Time-window sync breakdown — powers WorkflowTable (10s / 30s / 60s / 5min / 30min / 1hr).
	// Maps sync_logs status → the WorkflowTable columns:
	//   started   = all rows in window (every sync attempt that was logged)
	//   completed = status = 'success'
	//   failed    = status = 'failed'  AND error is NOT a 429
	//   timed_out = status = 'failed'  AND error LIKE '%429%'  (rate-limited = throttled)
	//   open      = queue_depth from Redis for the tenant (best-effort)
	r.GET("/v1/system/metrics/windows", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "slo"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}

		type winRow struct {
			Label     string  `json:"label"`
			Seconds   int     `json:"seconds"`
			Started   int     `json:"started"`
			Completed int     `json:"completed"`
			Failed    int     `json:"failed"`
			TimedOut  int     `json:"timed_out"`
			Open      int64   `json:"open"`
			P99Ms     float64 `json:"p100_latency_ms"` // kept as p100_latency_ms for compat
		}

		windows := []struct {
			label    string
			seconds  int
			interval string
		}{
			{"Last 10s", 10, "10 seconds"},
			{"Last 30s", 30, "30 seconds"},
			{"Last 60s", 60, "1 minute"},
			{"Last 5min", 300, "5 minutes"},
			{"Last 30min", 1800, "30 minutes"},
			{"Last 1hr", 3600, "1 hour"},
		}

		var results []gin.H
		for _, w := range windows {
			var started, completed, failed, timedOut int
			var inboundCompleted, inboundFailed int
			var p99 float64
			q := `
				SELECT
					COUNT(*),
					COUNT(*) FILTER (WHERE sl.status = 'success'),
					COUNT(*) FILTER (WHERE sl.status = 'failed' AND (sl.error_message IS NULL
					    OR (sl.error_message NOT LIKE '%429%' AND NOT (a.provider = 'google' AND sl.error_message LIKE '%403%')))),
					COUNT(*) FILTER (WHERE sl.status = 'failed' AND (sl.error_message LIKE '%429%'
					    OR (a.provider = 'google' AND sl.error_message LIKE '%403%'))),
					COALESCE(PERCENTILE_CONT(0.99) WITHIN GROUP (ORDER BY sl.duration_ms), 0),
					COUNT(*) FILTER (WHERE sl.status = 'success' AND sl.sync_type != 'outbound'),
					COUNT(*) FILTER (WHERE sl.status = 'failed'  AND sl.sync_type != 'outbound')
				FROM sync_logs sl
				JOIN calendars c ON sl.calendar_id = c.id
				JOIN accounts a ON c.account_id = a.id
				WHERE sl.created_at > NOW() - INTERVAL '` + w.interval + `'`
			if tenantID != "" {
				q += ` AND a.tenant_id = '` + tenantID + `'`
			}
			_ = sqlDB(appDB).QueryRow(q).Scan(&started, &completed, &failed, &timedOut, &p99,
				&inboundCompleted, &inboundFailed)

			rate := func(n int) string {
				if w.seconds == 0 {
					return "0.00/s"
				}
				return fmt.Sprintf("%.2f/s", float64(n)/float64(w.seconds))
			}

			results = append(results, gin.H{
				"label":             w.label,
				"seconds":           w.seconds,
				"started":           started,
				"completed":         completed,
				"failed":            failed,
				"timed_out":         timedOut,
				"cancelled":         0,
				"open":              0,
				"started_rate":      rate(started),
				"completed_rate":    rate(completed),
				"failed_rate":       rate(failed),
				"timed_out_rate":    rate(timedOut),
				"cancelled_rate":    "0.00/s",
				"open_rate":         "0.00/s",
				"p100_latency_ms":   p99,
				"inbound_completed": inboundCompleted,
				"inbound_failed":    inboundFailed,
				"inbound_rate":      rate(inboundCompleted),
			})
		}
		if results == nil {
			results = []gin.H{}
		}
		c.JSON(http.StatusOK, results)
	})

	// Aggregate sync stats broken down by provider × time window.
	// Returns one row per (provider, window) so the frontend can render a
	// windows-as-rows / providers-as-column-groups table.
	// Optional ?tenant_id= scopes to one tenant's calendars.
	r.GET("/v1/system/metrics/provider-windows", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "slo"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}

		windows := []struct {
			label    string
			seconds  int
			interval string
		}{
			{"Last 10s", 10, "10 seconds"},
			{"Last 30s", 30, "30 seconds"},
			{"Last 60s", 60, "1 minute"},
			{"Last 5min", 300, "5 minutes"},
			{"Last 30min", 1800, "30 minutes"},
			{"Last 1hr", 3600, "1 hour"},
			{"Last 6hr", 21600, "6 hours"},
			{"Last 24hr", 86400, "24 hours"},
		}

		// Collect distinct providers present in this tenant's data.
		// Use the longest window (24 h) so providers that have been quiet
		// for less than an hour still appear in the table.
		providerQ := `SELECT DISTINCT a.provider FROM sync_logs sl
			JOIN calendars c ON sl.calendar_id = c.id
			JOIN accounts a ON c.account_id = a.id
			WHERE sl.created_at > NOW() - INTERVAL '24 hours'`
		if tenantID != "" {
			providerQ += ` AND a.tenant_id = '` + tenantID + `'`
		}
		providerQ += ` ORDER BY a.provider`

		pRows, err := sqlDB(appDB).QueryContext(c.Request.Context(), providerQ)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		var providers []string
		for pRows.Next() {
			var p string
			if err := pRows.Scan(&p); err == nil {
				providers = append(providers, p)
			}
		}
		_ = pRows.Close()

		// For each window, query counts per provider using conditional aggregation
		// in one query (avoids N×M round-trips).
		var results []gin.H
		for _, w := range windows {
			// Build SELECT list: one FILTER clause per provider.
			selectClauses := `COUNT(*) AS total`
			for _, p := range providers {
				rlExpr := `sl.error_message LIKE '%%429%%'`
				notRLExpr := `(sl.error_message IS NULL OR sl.error_message NOT LIKE '%%429%%')`
				if p == "google" {
					rlExpr = `(sl.error_message LIKE '%%429%%' OR sl.error_message LIKE '%%403%%')`
					notRLExpr = `(sl.error_message IS NULL OR (sl.error_message NOT LIKE '%%429%%' AND sl.error_message NOT LIKE '%%403%%'))`
				}
				selectClauses += fmt.Sprintf(`,
					COUNT(*) FILTER (WHERE a.provider = '%s' AND sl.status = 'success') AS %s_ok,
					COUNT(*) FILTER (WHERE a.provider = '%s' AND sl.status = 'failed' AND `+notRLExpr+`) AS %s_err,
					COUNT(*) FILTER (WHERE a.provider = '%s' AND sl.status = 'failed' AND `+rlExpr+`) AS %s_rl,
					COALESCE(PERCENTILE_CONT(0.99) WITHIN GROUP (ORDER BY sl.duration_ms) FILTER (WHERE a.provider = '%s'), 0) AS %s_p99`,
					p, p, p, p, p, p, p, p)
			}
			q := `SELECT ` + selectClauses + `
				FROM sync_logs sl
				JOIN calendars c ON sl.calendar_id = c.id
				JOIN accounts a ON c.account_id = a.id
				WHERE sl.created_at > NOW() - INTERVAL '` + w.interval + `'`
			if tenantID != "" {
				q += ` AND a.tenant_id = '` + tenantID + `'`
			}

			row := sqlDB(appDB).QueryRowContext(c.Request.Context(), q)

			// Scan into a flat slice (total + 4 values per provider).
			dest := make([]interface{}, 1+len(providers)*4)
			var total int
			dest[0] = &total
			provOk  := make([]int,     len(providers))
			provErr := make([]int,     len(providers))
			provRL  := make([]int,     len(providers))
			provP99 := make([]float64, len(providers))
			for i := range providers {
				dest[1+i*4+0] = &provOk[i]
				dest[1+i*4+1] = &provErr[i]
				dest[1+i*4+2] = &provRL[i]
				dest[1+i*4+3] = &provP99[i]
			}
			if err := row.Scan(dest...); err != nil {
				// If no rows yet, push zeroes so the window row still appears.
				provOk  = make([]int,     len(providers))
				provErr = make([]int,     len(providers))
				provRL  = make([]int,     len(providers))
				provP99 = make([]float64, len(providers))
			}

			byProvider := gin.H{}
			for i, p := range providers {
				byProvider[p] = gin.H{
					"completed": provOk[i],
					"failed":    provErr[i],
					"timed_out": provRL[i],
					"p99_ms":    provP99[i],
				}
			}

			results = append(results, gin.H{
				"label":       w.label,
				"seconds":     w.seconds,
				"total":       total,
				"by_provider": byProvider,
			})
		}
		if results == nil {
			results = []gin.H{}
		}
		c.JSON(http.StatusOK, gin.H{
			"providers": providers,
			"windows":   results,
		})
	})

	// Per-calendar sync rates across all time windows — powers the new
	// "Calendar Sync Rate By Window" per-calendar table in the SLO dashboard.
	// Requires ?tenant_id= (returns empty without it).
	r.GET("/v1/system/metrics/calendar-sync-rates", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "slo"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if appDB == nil || tenantID == "" {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}

		// Step 1: fetch all calendars for the tenant with account info.
		type calInfo struct {
			CalendarID   string
			CalendarName string
			Provider     string
			Email        string
			AccountID    string
		}
		calRows, err := sqlDB(appDB).QueryContext(c.Request.Context(), `
			SELECT c.id, COALESCE(c.name, c.provider_calendar_id) AS name,
			       a.provider, a.email, a.id
			FROM calendars c
			JOIN accounts a ON c.account_id = a.id
			WHERE a.tenant_id = $1
			ORDER BY a.provider, a.email, c.name
		`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer calRows.Close()

		var cals []calInfo
		for calRows.Next() {
			var ci calInfo
			if err := calRows.Scan(&ci.CalendarID, &ci.CalendarName, &ci.Provider, &ci.Email, &ci.AccountID); err == nil {
				cals = append(cals, ci)
			}
		}
		_ = calRows.Close()

		if len(cals) == 0 {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}

		// Step 2: for each calendar, compute stats per window in one query using
		// conditional aggregation so we hit the DB once per calendar (not 6× per calendar).
		type windowStats struct {
			Started   int     `json:"started"`
			Completed int     `json:"completed"`
			Failed    int     `json:"failed"`
			Throttled int     `json:"timed_out"`
			P99Ms     float64 `json:"p99_ms"`
		}
		type calResult struct {
			CalendarID   string                 `json:"calendar_id"`
			CalendarName string                 `json:"calendar_name"`
			Provider     string                 `json:"provider"`
			Email        string                 `json:"email"`
			QueueDepth   int64                  `json:"queue_depth"`
			Windows      map[string]windowStats `json:"windows"`
		}

		windowDefs := []struct {
			key      string
			interval string
		}{
			{"10s", "10 seconds"},
			{"30s", "30 seconds"},
			{"60s", "1 minute"},
			{"5min", "5 minutes"},
			{"30min", "30 minutes"},
			{"1hr", "1 hour"},
		}

		var out []gin.H
		for _, cal := range cals {
			// Google returns 403 for userRateLimitExceeded in addition to 429.
			rlCond := `sl.error_message LIKE '%429%'`
			notRLCond := `(sl.error_message IS NULL OR sl.error_message NOT LIKE '%429%')`
			if cal.Provider == "google" {
				rlCond = `(sl.error_message LIKE '%429%' OR sl.error_message LIKE '%403%')`
				notRLCond = `(sl.error_message IS NULL OR (sl.error_message NOT LIKE '%429%' AND sl.error_message NOT LIKE '%403%'))`
			}

			windows := make(map[string]windowStats)
			for _, wd := range windowDefs {
				var ws windowStats
				_ = sqlDB(appDB).QueryRowContext(c.Request.Context(), `
					SELECT
						COUNT(*),
						COUNT(*) FILTER (WHERE sl.status = 'success'),
						COUNT(*) FILTER (WHERE sl.status = 'failed' AND `+notRLCond+`),
						COUNT(*) FILTER (WHERE sl.status = 'failed' AND `+rlCond+`),
						COALESCE(PERCENTILE_CONT(0.99) WITHIN GROUP (ORDER BY sl.duration_ms), 0)
					FROM sync_logs sl
					WHERE sl.calendar_id = $1 AND sl.created_at > NOW() - INTERVAL '`+wd.interval+`'
				`, cal.CalendarID).Scan(&ws.Started, &ws.Completed, &ws.Failed, &ws.Throttled, &ws.P99Ms)
				windows[wd.key] = ws
			}

			qd := queue.GetQueueDepth(c.Request.Context(), rdb, tenantID, cal.Provider, cal.Email, cal.CalendarID)

			out = append(out, gin.H{
				"calendar_id":   cal.CalendarID,
				"calendar_name": cal.CalendarName,
				"provider":      cal.Provider,
				"email":         cal.Email,
				"queue_depth":   qd,
				"windows":       windows,
			})
		}
		if out == nil {
			out = []gin.H{}
		}
		c.JSON(http.StatusOK, out)
	})

	// Get DLQ failures
	r.GET("/v1/system/dlq", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "dlq", "slo"), func(c *gin.Context) {
		if appDB == nil {
			c.JSON(http.StatusOK, gin.H{"items": []gin.H{}, "total": 0, "page": 1, "limit": 50})
			return
		}
		tenantID := c.Query("tenant_id")

		page, limit := 1, 50
		if v, err := strconv.Atoi(c.Query("page")); err == nil && v > 0 {
			page = v
		}
		if v, err := strconv.Atoi(c.Query("limit")); err == nil && v > 0 && v <= 200 {
			limit = v
		}
		offset := (page - 1) * limit

		var total int
		var rows *sql.Rows
		var err error
		if tenantID != "" {
			_ = appDB.QueryRow(`
				SELECT COUNT(*) FROM dead_letters
				WHERE status IN ('pending', 'retrying') AND tenant_id = $1
			`, tenantID).Scan(&total)
			rows, err = appDB.Query(`
				SELECT d.id, d.provider, d.error_message, d.retry_count, d.status, d.created_at,
				       c.id AS calendar_id, t.name AS tenant_name
				FROM dead_letters d
				LEFT JOIN calendars c ON d.calendar_id = c.id
				LEFT JOIN tenants t ON d.tenant_id = t.id
				WHERE d.status IN ('pending', 'retrying') AND d.tenant_id = $1
				ORDER BY d.created_at DESC
				LIMIT $2 OFFSET $3
			`, tenantID, limit, offset)
		} else {
			_ = appDB.QueryRow(`SELECT COUNT(*) FROM dead_letters WHERE status IN ('pending', 'retrying')`).Scan(&total)
			rows, err = appDB.Query(`
				SELECT d.id, d.provider, d.error_message, d.retry_count, d.status, d.created_at,
				       c.id AS calendar_id, t.name AS tenant_name
				FROM dead_letters d
				LEFT JOIN calendars c ON d.calendar_id = c.id
				LEFT JOIN tenants t ON d.tenant_id = t.id
				WHERE d.status IN ('pending', 'retrying')
				ORDER BY d.created_at DESC
				LIMIT $1 OFFSET $2
			`, limit, offset)
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var items []gin.H
		for rows.Next() {
			var id, provider, errorMsg, status string
			var retryCount int
			var createdAt time.Time
			var calID, tenantName sql.NullString
			if err := rows.Scan(&id, &provider, &errorMsg, &retryCount, &status, &createdAt, &calID, &tenantName); err == nil {
				items = append(items, gin.H{
					"id":         id,
					"source":     provider,
					"error":      errorMsg,
					"retries":    retryCount,
					"status":     status,
					"timestamp":  createdAt.Format(time.RFC3339),
					"calendarId": calID.String,
					"tenant":     tenantName.String,
				})
			}
		}
		if items == nil {
			items = []gin.H{}
		}
		c.JSON(http.StatusOK, gin.H{
			"items": items,
			"total": total,
			"page":  page,
			"limit": limit,
		})
	})

	// Recent sync activity feed — last N outbound sync_logs entries for a tenant.
	// Query params: tenant_id (required), limit (default 50, max 200), provider (optional filter)
	r.GET("/v1/system/sync-feed", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "activity"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if appDB == nil || tenantID == "" {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		limit := 50
		if l := c.Query("limit"); l != "" {
			if n, err := strconv.Atoi(l); err == nil && n > 0 && n <= 200 {
				limit = n
			}
		}
		providerFilter := c.Query("provider")

		query := `
			SELECT sl.id, sl.sync_type, sl.status, sl.duration_ms, sl.events_synced,
			       COALESCE(sl.error_message, '') AS error_message, sl.created_at,
			       c.id AS calendar_id, c.name AS calendar_name,
			       a.provider, a.email
			FROM sync_logs sl
			JOIN calendars c ON sl.calendar_id = c.id
			JOIN accounts  a ON c.account_id   = a.id
			WHERE a.tenant_id = $1`
		args := []interface{}{tenantID}
		if providerFilter != "" {
			args = append(args, providerFilter)
			query += fmt.Sprintf(" AND a.provider = $%d", len(args))
		}
		if syncTypeFilter := c.Query("sync_type"); syncTypeFilter != "" {
			args = append(args, syncTypeFilter)
			query += fmt.Sprintf(" AND sl.sync_type = $%d", len(args))
		}
		query += fmt.Sprintf(" ORDER BY sl.created_at DESC LIMIT %d", limit)

		rows, err := appDB.QueryContext(c.Request.Context(), query, args...)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var feed []gin.H
		for rows.Next() {
			var id, syncType, status, errMsg, calID, calName, provider, email string
			var durationMs, eventsSynced int
			var createdAt time.Time
			if err := rows.Scan(&id, &syncType, &status, &durationMs, &eventsSynced,
				&errMsg, &createdAt, &calID, &calName, &provider, &email); err != nil {
				continue
			}
			feed = append(feed, gin.H{
				"id":            id,
				"sync_type":     syncType,
				"status":        status,
				"provider":      provider,
				"email":         email,
				"calendar_id":   calID,
				"calendar_name": calName,
				"duration_ms":   durationMs,
				"events_synced": eventsSynced,
				"error":         errMsg,
				"ts":            createdAt.Format(time.RFC3339),
			})
		}
		if feed == nil {
			feed = []gin.H{}
		}
		c.JSON(http.StatusOK, feed)
	})

	// Admin event listing — reads events from the local DB for a given calendar and
	// optionally compares each event against the live provider to detect time conflicts.
	//
	// Query params:
	//   from        ISO 8601 lower bound (optional)
	//   to          ISO 8601 upper bound (optional)
	//   page        0-based page index (default 0)
	//   page_size   rows per page, 10–200 (default 50)
	//   compare     "true" → live-fetch from provider and diff times
	//   tenant_id   required when compare=true
	r.GET("/v1/system/calendars/:id/events", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		calendarID := c.Param("id")
		if appDB == nil {
			c.JSON(http.StatusOK, gin.H{"events": []gin.H{}, "total": 0})
			return
		}

		timeMin        := c.Query("from")
		timeMax        := c.Query("to")
		doCompare      := c.Query("compare") == "true"
		tenantID       := c.Query("tenant_id")
		syncStateFilter := c.Query("sync_state")

		page, pageSize := 0, 50
		if p, err := strconv.Atoi(c.Query("page")); err == nil && p >= 0 {
			page = p
		}
		if ps, err := strconv.Atoi(c.Query("page_size")); err == nil && ps >= 10 && ps <= 200 {
			pageSize = ps
		}

		// ── 1. Build shared WHERE clause ───────────────────────────────────────
		// COALESCE every nullable column so plain-string Scan never sees NULL.
		whereClause := " WHERE e.calendar_id = $1"
		whereArgs   := []interface{}{calendarID}

		if timeMin != "" {
			whereArgs = append(whereArgs, timeMin)
			whereClause += fmt.Sprintf(" AND e.end_time >= $%d::timestamptz", len(whereArgs))
		}
		if timeMax != "" {
			whereArgs = append(whereArgs, timeMax)
			whereClause += fmt.Sprintf(" AND e.start_time <= $%d::timestamptz", len(whereArgs))
		}
		if syncStateFilter != "" {
			whereArgs = append(whereArgs, syncStateFilter)
			whereClause += fmt.Sprintf(" AND COALESCE(e.sync_state,'synced') = $%d", len(whereArgs))
		}

		// ── 2. Total count (for pagination) ────────────────────────────────────
		var total int
		_ = appDB.QueryRowContext(c.Request.Context(),
			"SELECT COUNT(*) FROM events e"+whereClause, whereArgs...,
		).Scan(&total)

		// ── 3. Paginated data query ────────────────────────────────────────────
		const selectCols = `
			SELECT e.id,
			       COALESCE(e.provider_event_id, '')   AS provider_event_id,
			       COALESCE(e.title, '')               AS title,
			       COALESCE(e.description, '')         AS description,
			       COALESCE(e.location, '')            AS location,
			       e.start_time,
			       e.end_time,
			       COALESCE(e.timezone, 'UTC')         AS timezone,
			       COALESCE(e.status, 'confirmed')     AS status,
			       COALESCE(e.transparency, 'opaque')  AS transparency,
			       COALESCE(e.recurrence_rule, '')     AS recurrence_rule,
			       COALESCE(e.etag, '')                AS etag,
			       e.updated_at,
			       e.last_outbound_at,
			       e.last_inbound_at,
			       e.provider_start_time,
			       e.provider_end_time,
			       COALESCE(e.sync_state, 'synced')   AS sync_state
			FROM events e`

		dataArgs := append(append([]interface{}{}, whereArgs...), pageSize, page*pageSize)
		q := selectCols + whereClause +
			fmt.Sprintf(" ORDER BY e.start_time ASC LIMIT $%d OFFSET $%d",
				len(dataArgs)-1, len(dataArgs))

		rows, err := appDB.QueryContext(c.Request.Context(), q, dataArgs...)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		type eventRow struct {
			id, providerEventID, title, description, location string
			timezone, status, transparency, rrule, etag       string
			startTime, endTime, updatedAt                     time.Time
			lastOutboundAt    sql.NullTime
			lastInboundAt     sql.NullTime
			providerStartTime sql.NullTime
			providerEndTime   sql.NullTime
			syncState         string
		}
		var localRows []eventRow
		for rows.Next() {
			var r eventRow
			if err := rows.Scan(
				&r.id, &r.providerEventID, &r.title, &r.description, &r.location,
				&r.startTime, &r.endTime, &r.timezone, &r.status, &r.transparency,
				&r.rrule, &r.etag, &r.updatedAt,
				&r.lastOutboundAt, &r.lastInboundAt,
				&r.providerStartTime, &r.providerEndTime,
				&r.syncState,
			); err != nil {
				log.Printf("system/calendars events: scan error for calendar %s: %v", calendarID, err)
				continue
			}
			localRows = append(localRows, r)
		}
		_ = rows.Close()

		if len(localRows) == 0 {
			log.Printf("system/calendars events: 0 rows on page %d for calendar %s (from=%s to=%s total=%d)",
				page, calendarID, timeMin, timeMax, total)
		}

		// ── 4. Live provider comparison (optional) ─────────────────────────────
		// providerTimes maps provider_event_id → [start, end] in UTC.
		type provTimes struct{ start, end time.Time }
		providerMap := map[string]provTimes{}
		compareErr  := ""

		if doCompare && tenantID != "" && (timeMin != "" || timeMax != "") {
			cc, err := resolveCalendarCtx(c.Request.Context(), sqlDB(appDB), rdb, calendarID, tenantID, platformDefaults)
			if err != nil {
				compareErr = "could not resolve calendar credentials: " + err.Error()
			} else {
				// Use a wide window when only one bound is set.
				pMin := timeMin
				if pMin == "" {
					pMin = time.Now().UTC().Add(-365 * 24 * time.Hour).Format(time.RFC3339)
				}
				pMax := timeMax
				if pMax == "" {
					pMax = time.Now().UTC().Add(365 * 24 * time.Hour).Format(time.RFC3339)
				}

				switch cc.provider {
				case "google":
					resp, err := providers.NewGoogleClient(cc.accessToken).
						ListEventsTimeRange(c.Request.Context(), cc.providerCalendarID, pMin, pMax)
					if err != nil {
						compareErr = "google fetch failed: " + err.Error()
					} else {
						for _, item := range resp.Items {
							s := item.Start.DateTime
							if s == "" { s = item.Start.Date + "T00:00:00Z" }
							e := item.End.DateTime
							if e == "" { e = item.End.Date + "T00:00:00Z" }
							st, err1 := time.Parse(time.RFC3339, s)
							et, err2 := time.Parse(time.RFC3339, e)
							if err1 == nil && err2 == nil {
								providerMap[item.ID] = provTimes{st.UTC(), et.UTC()}
							}
						}
					}
				case "outlook":
					resp, err := providers.NewOutlookClient(cc.accessToken).
						ListEventsTimeRange(c.Request.Context(), cc.email, cc.providerCalendarID, pMin, pMax)
					if err != nil {
						compareErr = "outlook fetch failed: " + err.Error()
					} else {
						for _, item := range resp.Value {
							// Outlook returns local datetime + separate timezone name.
							// Parse in UTC as a best effort (timezone conversion requires full tz DB lookup).
							const outlookFmt = "2006-01-02T15:04:05.0000000"
							st, err1 := time.Parse(outlookFmt, item.Start.DateTime)
							et, err2 := time.Parse(outlookFmt, item.End.DateTime)
							if err1 != nil { st, err1 = time.Parse("2006-01-02T15:04:05", item.Start.DateTime) }
							if err2 != nil { et, err2 = time.Parse("2006-01-02T15:04:05", item.End.DateTime) }
							if err1 == nil && err2 == nil {
								providerMap[item.ID] = provTimes{st.UTC(), et.UTC()}
							}
						}
					}
				default:
					compareErr = "live comparison not supported for provider: " + cc.provider
				}
			}
		} else if doCompare && (timeMin == "" && timeMax == "") {
			compareErr = "select a time window to enable provider comparison"
		}

		// ── 3. Build response ──────────────────────────────────────────────────
		const layout = time.RFC3339
		events := make([]gin.H, 0, len(localRows))
		for _, r := range localRows {
			syncStatus := "" // not compared
			// provider_start/provider_end are sourced from the dedicated columns
			// written by the inbound sync — they reflect the actual provider value
			// as of the last inbound pass, independent of the tenant-canonical
			// start_time/end_time. Fall back to nil when no inbound sync has run.
			var provStart, provEnd any
			if r.providerStartTime.Valid {
				provStart = r.providerStartTime.Time.UTC().Format(layout)
				provEnd = r.providerEndTime.Time.UTC().Format(layout)
			}

			if doCompare {
				if r.providerEventID == "" {
					syncStatus = "local_only" // never pushed to provider
				} else if pt, ok := providerMap[r.providerEventID]; ok {
					// Live fetch succeeded — override with freshly-read provider times.
					provStart = pt.start.Format(layout)
					provEnd   = pt.end.Format(layout)
					// Compare truncated to minute precision to ignore sub-minute drift.
					localSMin := r.startTime.UTC().Truncate(time.Minute)
					localEMin := r.endTime.UTC().Truncate(time.Minute)
					if localSMin.Equal(pt.start.Truncate(time.Minute)) && localEMin.Equal(pt.end.Truncate(time.Minute)) {
						syncStatus = "in_sync"
					} else {
						syncStatus = "conflict"
					}
				} else {
					syncStatus = "not_in_provider"
				}
			}

			// tenant_start/tenant_end represent times that the tenant's side owns.
			// For pure inbound events (created on the provider, never pushed outbound),
			// SynCal did not set these — only provider_start/provider_end apply.
			var tenantStart, tenantEnd any
			if r.lastOutboundAt.Valid {
				tenantStart = r.startTime.UTC().Format(layout)
				tenantEnd = r.endTime.UTC().Format(layout)
			}

			events = append(events, gin.H{
				"id":                r.id,
				"provider_event_id": r.providerEventID,
				"title":             r.title,
				"description":       r.description,
				"location":          r.location,
				"tenant_start":      tenantStart,
				"tenant_end":        tenantEnd,
				// Legacy field aliases so existing frontend code still works.
				"start": r.startTime.UTC().Format(layout),
				"end":   r.endTime.UTC().Format(layout),
				"timezone":          r.timezone,
				"status":            r.status,
				"transparency":      r.transparency,
				"recurrence_rule":   r.rrule,
				"updated_at":        r.updatedAt.UTC().Format(layout),
				"sync_state":        r.syncState,
				// Comparison fields (empty when compare=false).
				"provider_start": provStart,
				"provider_end":   provEnd,
				"sync_status":    syncStatus,
			})
		}

		resp := gin.H{
			"events":    events,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
			"pages":     (total + pageSize - 1) / pageSize,
		}
		if compareErr != "" {
			resp["compare_error"] = compareErr
		}
		c.JSON(http.StatusOK, resp)
	})

	// Active rate-limit buckets — scans Redis for live rl:* keys and returns
	// their current usage, limits, and TTL for display in the Platform Health dashboard.
	r.GET("/v1/system/rate-buckets", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "slo", "accounts"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if rdb == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		ctx := c.Request.Context()

		// Serve from a short-lived cache so rapid polling (every few seconds) does
		// not fan out into dozens of sequential Redis + DB round trips per request.
		cacheKey := "sb:rate-buckets:" + tenantID
		if cached, err := rdb.Get(ctx, cacheKey).Bytes(); err == nil {
			c.Data(http.StatusOK, "application/json", cached)
			return
		}

		type bucket struct {
			Status      string `json:"status"`
			Dimension   string `json:"dimension"`
			ResolvedKey string `json:"resolved_key"`
			Algorithm   string `json:"algorithm"`
			Unit        string `json:"unit"`
			Limit       int64  `json:"limit"`
			Window      string `json:"window"`
			Used        int64  `json:"used"`
			InFlight    int64  `json:"in_flight"`
			Queued      int    `json:"queued"`
			Remaining   int64  `json:"remaining"`
			ResetsAt    string `json:"resets_at"`
		}

		// ── Step 1: pre-load all limit configs from DB in ONE query ──────────
		// Key: tenantID+":"+provider → fields from provider_rate_limits.
		type limitCfg struct {
			reqPerMin, accountRPM, maxConcurrent, userReqMin, userConcurrent int64
		}
		limits := map[string]limitCfg{}
		// accountProvider maps accountID → provider (for pqa key type).
		accountProvider := map[string]string{}
		if appDB != nil {
			if rows, err := sqlDB(appDB).QueryContext(ctx, `
				SELECT tenant_id::text, provider,
				       COALESCE(requests_per_minute,0),
				       COALESCE(account_rpm,0),
				       COALESCE(max_concurrent_syncs,0),
				       COALESCE(user_project_max_req_min,0),
				       COALESCE(user_project_max_concurrent,0)
				FROM provider_rate_limits`,
			); err == nil {
				for rows.Next() {
					var tid, prov string
					var lc limitCfg
					if rows.Scan(&tid, &prov, &lc.reqPerMin, &lc.accountRPM, &lc.maxConcurrent, &lc.userReqMin, &lc.userConcurrent) == nil {
						limits[tid+":"+prov] = lc
					}
				}
				rows.Close()
			}
			if rows, err := sqlDB(appDB).QueryContext(ctx, `SELECT id, provider FROM accounts`); err == nil {
				for rows.Next() {
					var aid, prov string
					if rows.Scan(&aid, &prov) == nil {
						accountProvider[aid] = prov
					}
				}
				rows.Close()
			}
		}

		// ── Step 2: SCAN all rl:* keys ────────────────────────────────────────
		var allKeys []string
		var cursor uint64
		for {
			batch, next, err := rdb.Scan(ctx, cursor, "rl:*", 300).Result()
			if err != nil {
				break
			}
			for _, k := range batch {
				if !strings.HasSuffix(k, ":seq") && !strings.Contains(k, ":cfg:") {
					allKeys = append(allKeys, k)
				}
			}
			cursor = next
			if cursor == 0 {
				break
			}
		}

		// ── Step 3: pipeline TYPE for all keys (1 round trip) ─────────────────
		type keyInfo struct {
			key  string
			typ  string
			used int64
			ttl  time.Duration
		}
		var validInfos []keyInfo
		if len(allKeys) > 0 {
			typePipe := rdb.Pipeline()
			typeCmds := make([]*redis.StatusCmd, len(allKeys))
			for i, k := range allKeys {
				typeCmds[i] = typePipe.Type(ctx, k)
			}
			typePipe.Exec(ctx) //nolint:errcheck

			// ── Step 4: pipeline value + TTL for valid keys (1 round trip) ────
			type pendingCmd struct {
				key   string
				typ   string
				zCard *redis.IntCmd
				get   *redis.StringCmd
				ttl   *redis.DurationCmd
			}
			valPipe := rdb.Pipeline()
			pending := make([]pendingCmd, 0, len(allKeys))
			for i, k := range allKeys {
				t, _ := typeCmds[i].Result()
				if t != "zset" && t != "string" {
					continue
				}
				p := pendingCmd{key: k, typ: t}
				if t == "zset" {
					p.zCard = valPipe.ZCard(ctx, k)
				} else {
					p.get = valPipe.Get(ctx, k)
				}
				p.ttl = valPipe.TTL(ctx, k)
				pending = append(pending, p)
			}
			valPipe.Exec(ctx) //nolint:errcheck

			for _, p := range pending {
				var used int64
				if p.typ == "zset" {
					used, _ = p.zCard.Result()
				} else {
					used, _ = p.get.Int64()
				}
				ttl, _ := p.ttl.Result()
				validInfos = append(validInfos, keyInfo{key: p.key, typ: p.typ, used: used, ttl: ttl})
			}
		}

		// ── Step 5: build bucket structs using the pre-loaded limit map ───────
		// These must stay in sync with defaultProviderLimits in ratelimit/provider_quota.go.
		defaultTenantRPM := map[string]int64{
			"google": 10000, "outlook": 4000, "caldav": 120, "ical": 30,
		}
		defaultAccountRPM := map[string]int64{
			"google": 600, "outlook": 240, "caldav": 30, "ical": 10,
		}
		var buckets []bucket
		for _, ki := range validInfos {
			parts := strings.SplitN(ki.key, ":", 6)
			if len(parts) < 3 {
				continue
			}
			b := bucket{Queued: 0, Used: ki.used}

			switch parts[1] {
			case "pq": // rl:pq:{provider}:{tenantID} — tenant RPM
				if len(parts) < 4 {
					continue
				}
				provider, tID := parts[2], parts[3]
				if tenantID != "" && tID != tenantID {
					continue
				}
				b.Dimension   = provider + "_tenant_requests"
				b.ResolvedKey = "tenant:" + tID[:min8(tID)] + "|provider:" + provider
				b.Algorithm   = "sliding_window"
				b.Unit        = "requests"
				b.Window      = "1m"
				lc := limits[tID+":"+provider]
				if lc.reqPerMin > 0 {
					b.Limit = lc.reqPerMin
				} else if def, ok := defaultTenantRPM[provider]; ok {
					b.Limit = def
				}

			case "pqa": // rl:pqa:{tenantID}:{accountID} — per-account RPM
				if len(parts) < 4 {
					continue
				}
				tID, accID := parts[2], parts[3]
				if tenantID != "" && tID != tenantID {
					continue
				}
				provider := accountProvider[accID]
				b.Dimension   = provider + "_account_requests"
				b.ResolvedKey = "tenant:" + tID[:min8(tID)] + "|account:" + accID[:min8(accID)]
				b.Algorithm   = "sliding_window"
				b.Unit        = "requests"
				b.Window      = "1m"
				if lc := limits[tID+":"+provider]; lc.accountRPM > 0 {
					b.Limit = lc.accountRPM
				} else if def, ok := defaultAccountRPM[provider]; ok {
					b.Limit = def
				}

			case "conc": // rl:conc:{provider}:{tenantID} — concurrent syncs
				if len(parts) < 4 {
					continue
				}
				provider, tID := parts[2], parts[3]
				if tenantID != "" && tID != tenantID {
					continue
				}
				b.Dimension   = provider + "_tenant_concurrent"
				b.ResolvedKey = "tenant:" + tID[:min8(tID)] + "|provider:" + provider
				b.Algorithm   = "concurrency"
				b.Unit        = "inflight"
				b.Window      = "-"
				if lc := limits[tID+":"+provider]; lc.maxConcurrent > 0 {
					b.Limit = lc.maxConcurrent
				}

			case "upq": // rl:upq:{provider}:{tenantID}:{userID} — per-user RPM
				if len(parts) < 5 {
					continue
				}
				provider, tID := parts[2], parts[3]
				if tenantID != "" && tID != tenantID {
					continue
				}
				userID := strings.Join(parts[4:], ":")
				b.Dimension   = provider + "_user_requests"
				b.ResolvedKey = "tenant:" + tID[:min8(tID)] + "|user:" + userID[:min8(userID)]
				b.Algorithm   = "sliding_window"
				b.Unit        = "requests"
				b.Window      = "1m"
				if lc := limits[tID+":"+provider]; lc.userReqMin > 0 {
					b.Limit = lc.userReqMin
				}

			case "uconc": // rl:uconc:{provider}:{tenantID}:{userID} — per-user concurrent
				if len(parts) < 5 {
					continue
				}
				provider, tID := parts[2], parts[3]
				if tenantID != "" && tID != tenantID {
					continue
				}
				userID := strings.Join(parts[4:], ":")
				b.Dimension   = provider + "_user_concurrent"
				b.ResolvedKey = "tenant:" + tID[:min8(tID)] + "|user:" + userID[:min8(userID)]
				b.Algorithm   = "concurrency"
				b.Unit        = "inflight"
				b.Window      = "-"
				if lc := limits[tID+":"+provider]; lc.userConcurrent > 0 {
					b.Limit = lc.userConcurrent
				}

			default:
				continue
			}

			if b.Limit > 0 {
				b.Remaining = b.Limit - b.Used
				if b.Remaining < 0 {
					b.Remaining = 0
				}
			}
			if b.Algorithm == "concurrency" {
				b.InFlight = b.Used
			}
			b.Status = "idle"
			if b.Used > 0 {
				b.Status = "active"
			}
			if ki.ttl > 0 {
				b.ResetsAt = time.Now().Add(ki.ttl).Format("15:04:05")
			}
			buckets = append(buckets, b)
		}

		// ── Step 6: idle virtual buckets for accounts with limits but no live key ─
		if appDB != nil {
			liveKeys := make(map[string]bool, len(buckets))
			for _, b := range buckets {
				liveKeys[b.ResolvedKey+"|"+b.Algorithm] = true
			}
			var idleArgs []interface{}
			idleQ := `
				SELECT a.email, a.provider, a.tenant_id::text,
				       COALESCE(prl.user_project_max_req_min, 0),
				       COALESCE(prl.user_project_max_concurrent, 0)
				FROM accounts a
				LEFT JOIN provider_rate_limits prl
				       ON prl.tenant_id = a.tenant_id AND prl.provider = a.provider
				WHERE a.status = 'active'
				  AND (prl.user_project_max_req_min > 0 OR prl.user_project_max_concurrent > 0)`
			if tenantID != "" {
				idleQ += ` AND a.tenant_id = $1`
				idleArgs = append(idleArgs, tenantID)
			}
			if rows, err := sqlDB(appDB).QueryContext(ctx, idleQ, idleArgs...); err == nil {
				for rows.Next() {
					var email, prov, tID string
					var maxReqMin, maxConcurrent int64
					if rows.Scan(&email, &prov, &tID, &maxReqMin, &maxConcurrent) != nil {
						continue
					}
					rk := "tenant:" + tID[:min8(tID)] + "|user:" + email[:min8(email)]
					if maxReqMin > 0 && !liveKeys[rk+"|sliding_window"] {
						buckets = append(buckets, bucket{
							Status: "idle", Dimension: prov + "_user_requests",
							ResolvedKey: rk, Algorithm: "sliding_window",
							Unit: "requests", Limit: maxReqMin, Window: "1m",
							Used: 0, Remaining: maxReqMin,
						})
					}
					if maxConcurrent > 0 && !liveKeys[rk+"|concurrency"] {
						buckets = append(buckets, bucket{
							Status: "idle", Dimension: prov + "_user_concurrent",
							ResolvedKey: rk, Algorithm: "concurrency",
							Unit: "inflight", Limit: maxConcurrent, Window: "-",
							Used: 0, Remaining: maxConcurrent,
						})
					}
				}
				rows.Close()
			}
		}

		if buckets == nil {
			buckets = []bucket{}
		}

		// Cache the response for 5 s so rapid polling doesn't re-do the work.
		if respBytes, err := json.Marshal(buckets); err == nil {
			rdb.Set(ctx, cacheKey, respBytes, 5*time.Second)
			c.Data(http.StatusOK, "application/json", respBytes)
		} else {
			c.JSON(http.StatusOK, buckets)
		}
	})

	// Reset a stuck concurrency slot counter.
	// DELETE /v1/system/rate-buckets/reset?provider=outlook&tenant_id=xxx&user=email@example.com
	// Zeroes the rl:conc or rl:uconc Redis key so leaked slots drain immediately.
	// Only affects the concurrency counter; sliding-window (RPM) keys are not touched.
	r.DELETE("/v1/system/rate-buckets/reset", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "slo"), func(c *gin.Context) {
		if rdb == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "redis not available"})
			return
		}
		provider := c.Query("provider")
		tenantID := c.Query("tenant_id")
		user := c.Query("user") // account email; omit to reset the tenant-level key
		if provider == "" || tenantID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "provider and tenant_id are required"})
			return
		}
		ctx := c.Request.Context()
		var deleted []string
		if user != "" {
			key := fmt.Sprintf("rl:uconc:%s:%s:%s", provider, tenantID, user)
			rdb.Del(ctx, key)
			deleted = append(deleted, key)
		} else {
			key := fmt.Sprintf("rl:conc:%s:%s", provider, tenantID)
			rdb.Del(ctx, key)
			deleted = append(deleted, key)
		}
		c.JSON(http.StatusOK, gin.H{"reset": deleted})
	})

	// Retry a DLQ item
	r.POST("/v1/system/dlq/:id/retry", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "dlq"), func(c *gin.Context) {
		dlqID := c.Param("id")
		if appDB != nil {
			var calendarID, provider sql.NullString
			if err := appDB.QueryRow("SELECT calendar_id, provider FROM dead_letters WHERE id = $1", dlqID).Scan(&calendarID, &provider); err == nil && calendarID.Valid {
				var tenantID, email sql.NullString
				_ = appDB.QueryRow(`SELECT a.tenant_id, a.email FROM calendars c JOIN accounts a ON c.account_id = a.id WHERE c.id = $1`, calendarID.String).Scan(&tenantID, &email)
				_ = queue.PublishWebhookToKafka(context.Background(), rdb, queue.WebhookNotification{
					CalendarID: calendarID.String,
					Provider:   provider.String,
					TenantID:   tenantID.String,
					Email:      email.String,
				})
				_, _ = appDB.Exec("UPDATE dead_letters SET status = 'retrying', retry_count = retry_count + 1, updated_at = NOW() WHERE id = $1", dlqID)
			}
		}
		c.JSON(http.StatusOK, gin.H{"status": "queued"})
	})

	// Discard a DLQ item
	r.DELETE("/v1/system/dlq/:id", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "dlq"), func(c *gin.Context) {
		dlqID := c.Param("id")
		if appDB != nil {
			_, _ = appDB.Exec("UPDATE dead_letters SET status = 'discarded', updated_at = NOW() WHERE id = $1", dlqID)
		}
		c.JSON(http.StatusOK, gin.H{"status": "discarded"})
	})

	// ----------------------------------------------------
	// EVENTS — account-scoped list + detail
	// ----------------------------------------------------

	// GET /v1/events — list events for a given account.
	// Query params:
	//   account_id  — required; filters to calendars owned by this account
	//   from        — ISO 8601 lower bound on start_time (optional)
	//   to          — ISO 8601 upper bound on start_time (optional)
	//   prov_from   — ISO 8601 lower bound for provider-start search (optional; filters same start_time column)
	//   prov_to     — ISO 8601 upper bound for provider-start search (optional)
	//   title       — substring match on event title (case-insensitive, optional)
	r.GET("/v1/events", func(c *gin.Context) {
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		accountID := c.Query("account_id")
		if accountID == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "account_id is required"})
			return
		}
		from            := c.Query("from")
		to              := c.Query("to")
		provFrom        := c.Query("prov_from")
		provTo          := c.Query("prov_to")
		title           := c.Query("title")
		syncStateFilter := c.Query("sync_state")

		args := []interface{}{accountID}
		where := "WHERE a.id = $1"

		if from != "" {
			args = append(args, from)
			where += fmt.Sprintf(" AND e.start_time >= $%d::timestamptz", len(args))
		}
		if to != "" {
			args = append(args, to)
			where += fmt.Sprintf(" AND e.start_time <= $%d::timestamptz", len(args))
		}
		if provFrom != "" {
			args = append(args, provFrom)
			where += fmt.Sprintf(" AND e.start_time >= $%d::timestamptz", len(args))
		}
		if provTo != "" {
			args = append(args, provTo)
			where += fmt.Sprintf(" AND e.start_time <= $%d::timestamptz", len(args))
		}
		if title != "" {
			args = append(args, "%"+title+"%")
			where += fmt.Sprintf(" AND e.title ILIKE $%d", len(args))
		}
		if syncStateFilter != "" {
			args = append(args, syncStateFilter)
			where += fmt.Sprintf(" AND COALESCE(e.sync_state,'synced') = $%d", len(args))
		}

		q := `
			SELECT e.id,
			       COALESCE(e.provider_event_id, '')      AS provider_event_id,
			       COALESCE(e.title, '')                  AS title,
			       e.start_time                           AS inbound_start,
			       e.end_time                             AS inbound_end,
			       COALESCE(e.timezone, 'UTC')            AS timezone,
			       COALESCE(e.status, 'confirmed')        AS status,
			       COALESCE(e.sync_state, 'synced')       AS sync_state,
			       e.last_inbound_at,
			       e.last_outbound_at,
			       COALESCE(a.provider, '')               AS provider,
			       COALESCE(a.email, '')                  AS account_email,
			       e.calendar_id
			FROM events e
			JOIN calendars c ON e.calendar_id = c.id
			JOIN accounts  a ON c.account_id  = a.id
			` + where + `
			ORDER BY e.start_time ASC
			LIMIT 1000`

		rows, err := appDB.QueryContext(c.Request.Context(), q, args...)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		type evtRow struct {
			id, providerEventID, title, timezone, status, syncState string
			provider, accountEmail, calendarID                      string
			inboundStart, inboundEnd                                time.Time
			lastInboundAt, lastOutboundAt                           *time.Time
		}

		out := make([]gin.H, 0, 64)
		for rows.Next() {
			var r evtRow
			if err := rows.Scan(
				&r.id, &r.providerEventID, &r.title,
				&r.inboundStart, &r.inboundEnd,
				&r.timezone, &r.status, &r.syncState,
				&r.lastInboundAt, &r.lastOutboundAt,
				&r.provider, &r.accountEmail, &r.calendarID,
			); err != nil {
				continue
			}
			const tf = time.RFC3339
			h := gin.H{
				"id":               r.id,
				"provider_event_id": r.providerEventID,
				"title":            r.title,
				// start_time is the canonical DB value — last write wins from either
				// direction. It is NOT exclusively inbound or outbound; labelling it
				// as such in the UI is incorrect.  Use sync_state and last_inbound_at /
				// last_outbound_at to determine which direction last touched the event.
				"inbound_start":    r.inboundStart.UTC().Format(tf),
				"inbound_end":      r.inboundEnd.UTC().Format(tf),
				"outbound_start":   r.inboundStart.UTC().Format(tf),
				"outbound_end":     r.inboundEnd.UTC().Format(tf),
				// Legacy aliases so existing callers don't break.
				"start":            r.inboundStart.UTC().Format(tf),
				"end":              r.inboundEnd.UTC().Format(tf),
				"timezone":         r.timezone,
				"status":           r.status,
				"sync_state":       r.syncState,
				"provider":         r.provider,
				"account_email":    r.accountEmail,
				"calendar_id":      r.calendarID,
			}
			if r.lastInboundAt != nil {
				h["last_inbound_at"] = r.lastInboundAt.UTC().Format(tf)
			}
			if r.lastOutboundAt != nil {
				h["last_outbound_at"] = r.lastOutboundAt.UTC().Format(tf)
			}
			out = append(out, h)
		}
		if out == nil {
			out = []gin.H{}
		}
		c.JSON(http.StatusOK, out)
	})

	// GET /v1/events/:id — single event detail.
	r.GET("/v1/events/:id", func(c *gin.Context) {
		if appDB == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "no database"})
			return
		}
		eventID := c.Param("id")
		var (
			id, providerEventID, title, description, location string
			timezone, status, syncState, provider, email      string
			recurrenceRule, etag, calendarID                  string
			startTime, endTime                                time.Time
			lastInboundAt, lastOutboundAt                     *time.Time
		)
		err := appDB.QueryRowContext(c.Request.Context(), `
			SELECT e.id,
			       COALESCE(e.provider_event_id, ''),
			       COALESCE(e.title, ''),
			       COALESCE(e.description, ''),
			       COALESCE(e.location, ''),
			       e.start_time, e.end_time,
			       COALESCE(e.timezone, 'UTC'),
			       COALESCE(e.status, 'confirmed'),
			       COALESCE(e.sync_state, 'synced'),
			       COALESCE(e.recurrence_rule, ''),
			       COALESCE(e.etag, ''),
			       e.last_inbound_at,
			       e.last_outbound_at,
			       COALESCE(a.provider, ''),
			       COALESCE(a.email, ''),
			       e.calendar_id
			FROM events e
			JOIN calendars c ON e.calendar_id = c.id
			JOIN accounts  a ON c.account_id  = a.id
			WHERE e.id = $1
		`, eventID).Scan(
			&id, &providerEventID, &title, &description, &location,
			&startTime, &endTime, &timezone, &status, &syncState,
			&recurrenceRule, &etag, &lastInboundAt, &lastOutboundAt,
			&provider, &email, &calendarID,
		)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}
		const tf = time.RFC3339
		h := gin.H{
			"id":               id,
			"provider_event_id": providerEventID,
			"title":            title,
			"description":      description,
			"location":         location,
			"inbound_start":    startTime.UTC().Format(tf),
			"inbound_end":      endTime.UTC().Format(tf),
			"outbound_start":   startTime.UTC().Format(tf),
			"outbound_end":     endTime.UTC().Format(tf),
			"start":            startTime.UTC().Format(tf),
			"end":              endTime.UTC().Format(tf),
			"timezone":         timezone,
			"status":           status,
			"sync_state":       syncState,
			"recurrence_rule":  recurrenceRule,
			"etag":             etag,
			"provider":         provider,
			"account_email":    email,
			"calendar_id":      calendarID,
		}
		if lastInboundAt != nil {
			h["last_inbound_at"] = lastInboundAt.UTC().Format(tf)
		}
		if lastOutboundAt != nil {
			h["last_outbound_at"] = lastOutboundAt.UTC().Format(tf)
		}
		c.JSON(http.StatusOK, h)
	})

	// ----------------------------------------------------
	// END-USER AUTHORIZATION FLOWS (PATTERN A)
	// ----------------------------------------------------

	// OAuth Initialize redirect URL generator
	r.GET("/v1/oauth/authorize", func(c *gin.Context) {
		provider := c.Query("provider")
		tenantID := c.Query("tenant_id")
		entityID := c.Query("entity_id")
		redirectURI := c.Query("redirect_uri")

		if provider == "" || tenantID == "" || entityID == "" || redirectURI == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Missing query parameters: provider, tenant_id, entity_id, redirect_uri"})
			return
		}

		// Load tenant's OAuth config overrides
		creds, err := auth.ResolveOAuthCredentials(sqlDB(appDB), rdb, tenantID, provider, platformDefaults)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		// Package the dynamic state payload with CSRF nonce
		stateMap := map[string]string{
			"tenant_id":    tenantID,
			"entity_id":    entityID,
			"redirect_uri": redirectURI,
			"provider":     provider,
			"nonce":        generateNonce(),
		}
		stateBytes, _ := json.Marshal(stateMap)
		encryptedState, _ := auth.Encrypt(stateBytes, auth.MasterKeySeed)
		stateHex := hex.EncodeToString(encryptedState)

		// Create redirect URL based on provider type
		oauthRedirect := cfg.Providers.OAuthRedirectURL
		var authURL string
		if provider == "google" {
			authURL = fmt.Sprintf(
				"https://accounts.google.com/o/oauth2/v2/auth?client_id=%s&redirect_uri=%s&response_type=code&scope=openid+email+profile+https://www.googleapis.com/auth/calendar&state=%s&access_type=offline&prompt=consent",
				creds.ClientID, oauthRedirect, stateHex,
			)
		} else { // outlook
			authURL = fmt.Sprintf(
				"https://login.microsoftonline.com/common/oauth2/v2.0/authorize?client_id=%s&response_type=code&redirect_uri=%s&response_mode=query&scope=openid+profile+offline_access+User.Read+Calendars.Read+Calendars.ReadWrite&state=%s",
				creds.ClientID, oauthRedirect, stateHex,
			)
		}

		c.JSON(http.StatusOK, gin.H{"url": authURL})
	})

	// OAuth callback endpoint
	r.GET("/v1/oauth/callback", func(c *gin.Context) {
		code := c.Query("code")
		stateHex := c.Query("state")

		if code == "" || stateHex == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Missing code or state parameters"})
			return
		}

		// Decrypt state parameter
		encryptedState, err := hex.DecodeString(stateHex)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid state token"})
			return
		}

		stateBytes, err := auth.Decrypt(encryptedState, auth.MasterKeySeed)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Failed to decrypt state parameter"})
			return
		}

		var stateMap map[string]string
		_ = json.Unmarshal(stateBytes, &stateMap)

		tenantID := stateMap["tenant_id"]
		entityID := stateMap["entity_id"]
		redirectURI := stateMap["redirect_uri"]
		provider := stateMap["provider"]
		// Load tenant's OAuth config overrides to get client_id and client_secret
		creds, err := auth.ResolveOAuthCredentials(sqlDB(appDB), rdb, tenantID, provider, platformDefaults)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to resolve provider credentials"})
			return
		}

		// Exchange code for tokens and fetch real user email
		var refreshToken, accessToken, userEmail string
		callbackURL := cfg.Providers.OAuthRedirectURL
		if provider == "google" {
			tokenResp, err := providers.ExchangeGoogleOAuthCode(c.Request.Context(), creds.ClientID, creds.ClientSecret, code, callbackURL)
			if err != nil {
				c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
				return
			}
			refreshToken = tokenResp.RefreshToken
			accessToken = tokenResp.AccessToken
			// Primary: extract email from id_token (no extra HTTP call)
			if tokenResp.IDToken != "" {
				userEmail = providers.EmailFromIDToken(tokenResp.IDToken)
			}
			// Fallback: call userinfo endpoint
			if userEmail == "" {
				if info, infoErr := providers.GetGoogleUserInfo(c.Request.Context(), accessToken); infoErr == nil {
					userEmail = info.Email
				} else {
					log.Printf("google userinfo error: %v", infoErr)
				}
			}
		} else if provider == "outlook" {
			tokenResp, err := providers.ExchangeOutlookOAuthCode(c.Request.Context(), creds.ClientID, creds.ClientSecret, code, callbackURL, "common")
			if err != nil {
				c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
				return
			}
			refreshToken = tokenResp.RefreshToken
			accessToken = tokenResp.AccessToken
			if info, infoErr := providers.GetOutlookUserInfo(c.Request.Context(), accessToken); infoErr == nil {
				userEmail = info.Mail
				if userEmail == "" {
					userEmail = info.UserPrincipalName
				}
			} else {
				log.Printf("outlook userinfo error: %v", infoErr)
			}
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Unsupported provider"})
			return
		}

		if userEmail == "" {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to retrieve user email from provider — ensure openid and email scopes are granted"})
			return
		}

		encryptedCreds, err := auth.Encrypt([]byte(refreshToken), auth.MasterKeySeed)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to encrypt credentials"})
			return
		}

		if err := ratelimit.CheckAccountLimit(sqlDB(appDB), provider, tenantID); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
			return
		}

		tx, err := appDB.BeginTx(c.Request.Context(), nil)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer tx.Rollback()

		// Upsert account and retrieve the canonical ID via RETURNING.
		accountID := uuid.New().String()
		err = tx.QueryRowContext(c.Request.Context(), `
			INSERT INTO accounts (id, tenant_id, entity_id, provider, email, status, encrypted_credentials, kms_key_version, token_expires_at)
			VALUES ($1, $2, $3, $4, $5, 'active', $6, 'v1', NOW() + INTERVAL '1 hour')
			ON CONFLICT (email, provider) DO UPDATE SET
				tenant_id             = EXCLUDED.tenant_id,
				entity_id             = EXCLUDED.entity_id,
				encrypted_credentials = EXCLUDED.encrypted_credentials,
				status                = 'active',
				token_expires_at      = EXCLUDED.token_expires_at,
				updated_at            = NOW()
			RETURNING id
		`, accountID, tenantID, entityID, provider, userEmail, encryptedCreds).Scan(&accountID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		if err := tx.Commit(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		// Redirect to the tenant's redirect URI with account_id so their UI can
		// present the calendar picker (GET /v1/accounts/:id/calendars/available).
		// No calendar is created yet — the tenant calls POST /v1/accounts/:id/calendars
		// once the user has chosen which calendars to sync and at what direction.
		parsed, parseErr := url.Parse(redirectURI)
		if parseErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "invalid redirect_uri in state"})
			return
		}
		q := parsed.Query()
		q.Set("status", "success")
		q.Set("account_id", accountID)
		q.Set("entity_id", entityID)
		q.Set("provider", provider)
		q.Set("email", userEmail)
		// Issue a short-lived connect token so the public CalendarPicker can call
		// the available-calendars and add-calendar endpoints without an admin session.
		if ct, tokenErr := generateAdminToken(); tokenErr == nil && rdb != nil {
			rdb.SetEX(c.Request.Context(), "connect:"+ct, accountID, 15*time.Minute)
			q.Set("connect_token", ct)
		}
		parsed.RawQuery = q.Encode()
		c.Redirect(http.StatusFound, parsed.String())
	})

	// ----------------------------------------------------
	// TOKEN INGESTION ENDPOINT (PATTERN B)
	// ----------------------------------------------------
	tenantProtected := r.Group("/v1")
	tenantProtected.Use(auth.APIKeyAuthMiddleware(sqlDB(appDB), rdb))
	// No API-gateway rate limit. All write requests are accepted and enqueued in
	// Kafka immediately (202 Accepted). The outbound worker drains the queue at
	// the rate configured per-provider in provider_rate_limits, honouring RPM,
	// concurrent-sync, and per-user limits before each provider API call.

	tenantProtected.POST("/accounts/import", func(c *gin.Context) {
		tenantID := c.GetString("tenant_id")
		var req struct {
			EntityID    string `json:"entity_id" binding:"required"`
			Provider    string `json:"provider" binding:"required"`
			Email       string `json:"email" binding:"required"`
			Credentials struct {
				AccessToken  string `json:"access_token" binding:"required"`
				RefreshToken string `json:"refresh_token" binding:"required"`
				ExpiresAt    string `json:"expires_at"`
			} `json:"credentials" binding:"required"`
		}

		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		// Encrypt refresh token
		encryptedCreds, err := auth.Encrypt([]byte(req.Credentials.RefreshToken), auth.MasterKeySeed)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to encrypt credentials"})
			return
		}

		tx, err := appDB.BeginTx(c.Request.Context(), nil)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer tx.Rollback()

		accountID := uuid.New().String()
		_, err = tx.ExecContext(c.Request.Context(), `
			INSERT INTO accounts (id, tenant_id, entity_id, provider, email, status, encrypted_credentials, kms_key_version)
			VALUES ($1, $2, $3, $4, $5, 'active', $6, 'v1')
		`, accountID, tenantID, req.EntityID, req.Provider, req.Email, encryptedCreds)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		calendarID := uuid.New().String()
		_, err = tx.ExecContext(c.Request.Context(), `
			INSERT INTO calendars (id, account_id, provider_calendar_id, name, is_primary)
			VALUES ($1, $2, $3, 'Primary Calendar', TRUE)
		`, calendarID, accountID, "primary")
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		if err := tx.Commit(); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		// Start Cadence workflows + initial Kafka signal (same as OAuth callback path).
		go bootCalendarWorkflows(cadenceClient, cfg.CadenceTaskList, calendarID)
		_ = queue.PublishWebhookToKafka(context.Background(), rdb, queue.WebhookNotification{
			CalendarID: calendarID, Provider: req.Provider,
			TenantID: tenantID, Email: req.Email, UserID: req.EntityID,
		})

		c.JSON(http.StatusCreated, gin.H{"status": "imported", "account_id": accountID, "calendar_id": calendarID})
	})

	tenantProtected.GET("/tenant-portal/accounts", func(c *gin.Context) {
		tenantID := c.GetString("tenant_id")
		if appDB == nil {
			c.JSON(http.StatusOK, gin.H{"accounts": []gin.H{}})
			return
		}
		rows, err := appDB.Query(`
			SELECT id, entity_id, provider, email, status, updated_at
			FROM accounts
			WHERE tenant_id = $1
			ORDER BY updated_at DESC
		`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		accounts := make([]gin.H, 0)
		for rows.Next() {
			var id, entityID, provider, email, status string
			var updatedAt time.Time
			if err := rows.Scan(&id, &entityID, &provider, &email, &status, &updatedAt); err == nil {
				accounts = append(accounts, gin.H{
					"id":         id,
					"entity_id":  entityID,
					"provider":   provider,
					"email":      email,
					"status":     status,
					"updated_at": updatedAt,
				})
			}
		}
		c.JSON(http.StatusOK, gin.H{"accounts": accounts})
	})

	tenantProtected.POST("/tenant-portal/oauth-url", func(c *gin.Context) {
		tenantID := c.GetString("tenant_id")
		var req struct {
			Provider    string `json:"provider" binding:"required"`
			EntityID    string `json:"entity_id" binding:"required"`
			RedirectURI string `json:"redirect_uri" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		url := fmt.Sprintf("/v1/oauth/authorize?provider=%s&tenant_id=%s&entity_id=%s&redirect_uri=%s",
			url.QueryEscape(req.Provider), url.QueryEscape(tenantID), url.QueryEscape(req.EntityID), url.QueryEscape(req.RedirectURI))
		c.JSON(http.StatusOK, gin.H{
			"authorize_path": url,
			"redirect_urls": gin.H{
				"google":  cfg.Providers.OAuthRedirectURL,
				"outlook": cfg.Providers.OAuthRedirectURL,
			},
		})
	})

	r.POST("/v1/tenants/:id/rate-limits", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		tenantID := c.Param("id")
		var req struct {
			RequestsPerMinute int `json:"requests_per_minute" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.RequestsPerMinute <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "requests_per_minute must be > 0"})
			return
		}
		if appDB != nil {
			_, err := appDB.Exec(`
				INSERT INTO tenant_rate_limits (tenant_id, requests_per_minute, updated_at)
				VALUES ($1, $2, NOW())
				ON CONFLICT (tenant_id) DO UPDATE SET requests_per_minute = EXCLUDED.requests_per_minute, updated_at = NOW()
			`, tenantID, req.RequestsPerMinute)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
		auth.InvalidateLimitCache(rdb, tenantID, "", "")
		c.JSON(http.StatusOK, gin.H{"tenant_id": tenantID, "requests_per_minute": req.RequestsPerMinute})
	})

	r.POST("/v1/tenants/:id/projects/:projectID/rate-limits", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		tenantID := c.Param("id")
		projectID := c.Param("projectID")
		var req struct {
			RequestsPerMinute int    `json:"requests_per_minute" binding:"required"`
			UserID            string `json:"user_id"`
			Email             string `json:"email"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.RequestsPerMinute <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "requests_per_minute must be > 0"})
			return
		}
		if appDB != nil {
			if req.UserID == "" && req.Email == "" {
				_, err := appDB.Exec(`
					INSERT INTO project_rate_limits (tenant_id, project_id, requests_per_minute, updated_at)
					VALUES ($1, $2, $3, NOW())
					ON CONFLICT (tenant_id, project_id) DO UPDATE SET requests_per_minute = EXCLUDED.requests_per_minute, updated_at = NOW()
				`, tenantID, projectID, req.RequestsPerMinute)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
			} else {
				_, err := appDB.Exec(`
					INSERT INTO user_rate_limits (tenant_id, project_id, user_id, email, requests_per_minute, updated_at)
					VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, NOW())
				`, tenantID, projectID, req.UserID, req.Email, req.RequestsPerMinute)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
			}
		}
		c.JSON(http.StatusOK, gin.H{
			"tenant_id":           tenantID,
			"project_id":          projectID,
			"user_id":             req.UserID,
			"email":               req.Email,
			"requests_per_minute": req.RequestsPerMinute,
			"scope": func() string {
				if req.UserID != "" || req.Email != "" {
					return "user"
				}
				return "project"
			}(),
		})
	})

	// GET /v1/tenants/:id/provider-rate-limits — return all per-provider quota rows for the tenant
	r.GET("/v1/tenants/:id/provider-rate-limits", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "providers"), func(c *gin.Context) {
		tenantID := c.Param("id")
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		rows, err := appDB.QueryContext(c.Request.Context(),
			`SELECT provider, requests_per_minute, requests_per_day,
			        account_rpm,
			        max_accounts, max_concurrent_syncs,
			        user_project_max_req_min, user_project_max_concurrent,
			        updated_at
			 FROM provider_rate_limits WHERE tenant_id = $1`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		result := make([]gin.H, 0)
		for rows.Next() {
			var provider string
			var rpm, rpd, accRPM, maxAcc, maxConc, upRPM, upConc int
			var updatedAt time.Time
			if err := rows.Scan(&provider, &rpm, &rpd, &accRPM, &maxAcc, &maxConc, &upRPM, &upConc, &updatedAt); err != nil {
				continue
			}
			result = append(result, gin.H{
				"provider":                    provider,
				"requests_per_minute":         rpm,
				"requests_per_day":            rpd,
				"account_rpm":                 accRPM,
				"max_accounts":                maxAcc,
				"max_concurrent_syncs":        maxConc,
				"user_project_max_req_min":    upRPM,
				"user_project_max_concurrent": upConc,
				"updated_at":                  updatedAt,
			})
		}
		c.JSON(http.StatusOK, result)
	})

	// POST /v1/tenants/:id/provider-rate-limits — upsert a per-provider quota for the tenant.
	// This is the value CheckProviderQuota reads at sync time from provider_rate_limits.
	r.POST("/v1/tenants/:id/provider-rate-limits", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "providers"), func(c *gin.Context) {
		tenantID := c.Param("id")
		var req struct {
			Provider                 string `json:"provider" binding:"required"`
			RequestsPerMinute        int    `json:"requests_per_minute" binding:"required"`
			RequestsPerDay           int    `json:"requests_per_day"`
			AccountRPM               int    `json:"account_rpm"`
			MaxAccounts              int    `json:"max_accounts"`
			MaxConcurrentSyncs       int    `json:"max_concurrent_syncs"`
			UserProjectMaxReqMin     int    `json:"user_project_max_req_min"`
			UserProjectMaxConcurrent int    `json:"user_project_max_concurrent"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.RequestsPerMinute <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "provider and requests_per_minute > 0 are required"})
			return
		}
		if req.RequestsPerDay <= 0 {
			req.RequestsPerDay = req.RequestsPerMinute * 60 * 24
		}
		if appDB != nil {
			_, err := appDB.ExecContext(c.Request.Context(), `
				INSERT INTO provider_rate_limits (
					tenant_id, provider,
					requests_per_minute, requests_per_day,
					account_rpm,
					max_accounts, max_concurrent_syncs,
					user_project_max_req_min, user_project_max_concurrent,
					updated_at
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())
				ON CONFLICT (tenant_id, provider) DO UPDATE SET
					requests_per_minute          = EXCLUDED.requests_per_minute,
					requests_per_day             = EXCLUDED.requests_per_day,
					account_rpm                  = EXCLUDED.account_rpm,
					max_accounts                 = EXCLUDED.max_accounts,
					max_concurrent_syncs         = EXCLUDED.max_concurrent_syncs,
					user_project_max_req_min     = EXCLUDED.user_project_max_req_min,
					user_project_max_concurrent  = EXCLUDED.user_project_max_concurrent,
					updated_at                   = NOW()
			`, tenantID, req.Provider,
				req.RequestsPerMinute, req.RequestsPerDay,
				req.AccountRPM,
				req.MaxAccounts, req.MaxConcurrentSyncs,
				req.UserProjectMaxReqMin, req.UserProjectMaxConcurrent)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
		}
		ratelimit.InvalidateProviderLimitCache(rdb, tenantID, req.Provider)
		c.JSON(http.StatusOK, gin.H{
			"tenant_id":                   tenantID,
			"provider":                    req.Provider,
			"requests_per_minute":         req.RequestsPerMinute,
			"requests_per_day":            req.RequestsPerDay,
			"account_rpm":                 req.AccountRPM,
			"max_accounts":                req.MaxAccounts,
			"max_concurrent_syncs":        req.MaxConcurrentSyncs,
			"user_project_max_req_min":    req.UserProjectMaxReqMin,
			"user_project_max_concurrent": req.UserProjectMaxConcurrent,
		})
	})

	// List API keys for a tenant (shows prefix only, never the secret)
	r.GET("/v1/tenants/:id/keys", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		tenantID := c.Param("id")
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		rows, err := appDB.Query(`
			SELECT id, key_prefix, name, created_at, environment
			FROM tenant_api_keys
			WHERE tenant_id = $1
			ORDER BY created_at DESC
		`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		keys := make([]gin.H, 0)
		for rows.Next() {
			var id, prefix, name, environment string
			var createdAt time.Time
			if err := rows.Scan(&id, &prefix, &name, &createdAt, &environment); err == nil {
				keys = append(keys, gin.H{
					"id":          id,
					"key_prefix":  prefix,
					"name":        name,
					"created_at":  createdAt,
					"environment": environment,
				})
			}
		}
		c.JSON(http.StatusOK, keys)
	})

	// List OAuth configs for a tenant (hides encrypted secret)
	r.GET("/v1/tenants/:id/oauth-configs", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "providers"), func(c *gin.Context) {
		tenantID := c.Param("id")
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		rows, err := appDB.Query(`
			SELECT provider, client_id, updated_at
			FROM tenant_oauth_configs
			WHERE tenant_id = $1
			ORDER BY provider
		`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		configs := make([]gin.H, 0)
		for rows.Next() {
			var provider, clientID string
			var updatedAt time.Time
			if err := rows.Scan(&provider, &clientID, &updatedAt); err == nil {
				configs = append(configs, gin.H{
					"provider":   provider,
					"client_id":  clientID,
					"updated_at": updatedAt,
				})
			}
		}
		c.JSON(http.StatusOK, configs)
	})

	// Get all rate limits configured for a tenant (tenant, project, and user levels)
	r.GET("/v1/tenants/:id/rate-limits", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "console"), func(c *gin.Context) {
		tenantID := c.Param("id")
		result := gin.H{
			"tenant_limit":   nil,
			"project_limits": []gin.H{},
			"user_limits":    []gin.H{},
		}
		if appDB == nil {
			c.JSON(http.StatusOK, result)
			return
		}
		var rpm int
		if err := appDB.QueryRow(`SELECT requests_per_minute FROM tenant_rate_limits WHERE tenant_id = $1`, tenantID).Scan(&rpm); err == nil {
			result["tenant_limit"] = gin.H{"requests_per_minute": rpm}
		}
		projRows, err := appDB.Query(`SELECT project_id, requests_per_minute, updated_at FROM project_rate_limits WHERE tenant_id = $1`, tenantID)
		if err == nil {
			defer projRows.Close()
			projLimits := make([]gin.H, 0)
			for projRows.Next() {
				var projID string
				var projRPM int
				var updatedAt time.Time
				if err := projRows.Scan(&projID, &projRPM, &updatedAt); err == nil {
					projLimits = append(projLimits, gin.H{
						"project_id":          projID,
						"requests_per_minute": projRPM,
						"updated_at":          updatedAt,
					})
				}
			}
			result["project_limits"] = projLimits
		}
		userRows, err := appDB.Query(`SELECT project_id, user_id, email, requests_per_minute, updated_at FROM user_rate_limits WHERE tenant_id = $1`, tenantID)
		if err == nil {
			defer userRows.Close()
			userLimits := make([]gin.H, 0)
			for userRows.Next() {
				var projID string
				var userID, email sql.NullString
				var userRPM int
				var updatedAt time.Time
				if err := userRows.Scan(&projID, &userID, &email, &userRPM, &updatedAt); err == nil {
					userLimits = append(userLimits, gin.H{
						"project_id":          projID,
						"user_id":             userID.String,
						"email":               email.String,
						"requests_per_minute": userRPM,
						"updated_at":          updatedAt,
					})
				}
			}
			result["user_limits"] = userLimits
		}
		c.JSON(http.StatusOK, result)
	})

	// Re-register the provider webhook subscription for a calendar.
	// Use this whenever WEBHOOK_BASE_URL changes (new tunnel URL) or after the
	// watch channel expires without automatic renewal.
	//
	// This terminates the running CalendarSyncWorkflow and starts a fresh one so
	// RegisterWebhookActivity executes again with the current WEBHOOK_BASE_URL.
	r.POST("/v1/calendars/:id/re-register-webhook", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		calendarID := c.Param("id")

		if cadenceClient == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Cadence unavailable"})
			return
		}

		ctx := c.Request.Context()
		workflowID := "calendar-sync-" + calendarID

		// Terminate the running workflow so the fresh one re-runs RegisterWebhookActivity.
		termErr := cadenceClient.TerminateWorkflow(ctx, workflowID, "", "re-register-webhook requested via API", nil)
		if termErr != nil {
			log.Printf("api: re-register-webhook: terminate workflow %s: %v (may already be stopped)", workflowID, termErr)
		}

		// Start a fresh workflow — RegisterWebhookActivity runs on first execution.
		bootCalendarWorkflows(cadenceClient, cfg.CadenceTaskList, calendarID)

		log.Printf("api: re-register-webhook: calendar=%s terminated old workflow and started fresh", calendarID)
		c.JSON(http.StatusAccepted, gin.H{
			"status":      "re-registration_queued",
			"calendar_id": calendarID,
			"message":     "Old CalendarSyncWorkflow terminated. Fresh workflow started — RegisterWebhookActivity will run with current WEBHOOK_BASE_URL.",
		})
	})

	// Force-sync a specific calendar immediately
	r.POST("/v1/calendars/:id/force-sync", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "accounts"), func(c *gin.Context) {
		calendarID := c.Param("id")
		var provider, tenantID, email string
		if appDB != nil {
			_ = appDB.QueryRow(`SELECT a.provider, a.tenant_id, a.email FROM calendars cal JOIN accounts a ON cal.account_id = a.id WHERE cal.id = $1`, calendarID).Scan(&provider, &tenantID, &email)
		}
		// Ensure the workflow is running before signalling — if it was never started or
		// crashed, this boots it so the Kafka notification is not silently dropped.
		bootCalendarWorkflows(cadenceClient, cfg.CadenceTaskList, calendarID)
		if err := queue.PublishWebhookToKafka(context.Background(), rdb, queue.WebhookNotification{
			CalendarID: calendarID,
			Provider:   provider,
			TenantID:   tenantID,
			Email:      email,
		}); err != nil {
			log.Printf("force-sync: failed to enqueue calendar %s: %v", calendarID, err)
		}
		c.JSON(http.StatusAccepted, gin.H{"status": "sync_queued", "calendar_id": calendarID})
	})

	// ── Outbound webhook endpoints ────────────────────────────────────

	// List registered endpoints for a tenant
	r.GET("/v1/tenant-webhooks", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "webhooks"), func(c *gin.Context) {
		tenantID := c.Query("tenant_id")
		if appDB == nil || tenantID == "" {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}
		rows, err := appDB.QueryContext(c.Request.Context(),
			`SELECT id, url, array_to_json(event_types)::text, active, failure_count, last_delivery_at, created_at
			 FROM tenant_webhooks WHERE tenant_id = $1 ORDER BY created_at DESC`, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()
		webhooks := make([]gin.H, 0)
		for rows.Next() {
			var id, url, eventTypesJSON string
			var active bool
			var failureCount int
			var lastDelivery *time.Time
			var createdAt time.Time
			if err := rows.Scan(&id, &url, &eventTypesJSON, &active, &failureCount, &lastDelivery, &createdAt); err != nil {
				continue
			}
			var eventTypes []string
			_ = json.Unmarshal([]byte(eventTypesJSON), &eventTypes)
			if eventTypes == nil {
				eventTypes = []string{}
			}
			entry := gin.H{
				"id":           id,
				"url":          url,
				"event_types":  eventTypes,
				"active":       active,
				"failure_count": failureCount,
				"created_at":   createdAt,
			}
			if lastDelivery != nil {
				entry["last_delivery_at"] = *lastDelivery
			} else {
				entry["last_delivery_at"] = "0001-01-01T00:00:00Z"
			}
			webhooks = append(webhooks, entry)
		}
		c.JSON(http.StatusOK, webhooks)
	})

	// Register a new outbound webhook endpoint for a tenant
	r.POST("/v1/tenant-webhooks", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "webhooks"), func(c *gin.Context) {
		var req struct {
			TenantID   string   `json:"tenant_id" binding:"required"`
			URL        string   `json:"url" binding:"required"`
			EventTypes []string `json:"event_types"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if len(req.EventTypes) == 0 {
			req.EventTypes = []string{
				"calendar.synced",
				"event.inbound.created",
				"event.inbound.pending_ack",
				"event.inbound.updated",
				"event.inbound.deleted",
				"event.created",
				"event.updated",
				"event.deleted",
			}
		}
		// Generate a cryptographically random signing secret.
		secretBytes := make([]byte, 32)
		if _, err := rand.Read(secretBytes); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to generate signing secret"})
			return
		}
		signingSecret := hex.EncodeToString(secretBytes)

		if appDB == nil {
			c.JSON(http.StatusCreated, gin.H{"signing_secret": signingSecret})
			return
		}

		// SEC-5 FIX: encrypt the signing secret before storing.
		// signing_secret column is intentionally stored as empty string; the canonical
		// source of truth is encrypted_signing_secret (BYTEA, AES-256-GCM).
		encryptedSecret, err := auth.Encrypt([]byte(signingSecret), auth.MasterKeySeed)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to encrypt signing secret"})
			return
		}

		eventTypesJSON, _ := json.Marshal(req.EventTypes)
		var id string
		err = appDB.QueryRowContext(c.Request.Context(),
			`INSERT INTO tenant_webhooks (tenant_id, url, signing_secret, encrypted_signing_secret, event_types)
			 VALUES ($1, $2, '', $3, ARRAY(SELECT json_array_elements_text($4::json))) RETURNING id`,
			req.TenantID, req.URL, encryptedSecret, string(eventTypesJSON),
		).Scan(&id)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		// Return the plaintext secret to the caller once — it is never stored in plaintext.
		c.JSON(http.StatusCreated, gin.H{"id": id, "signing_secret": signingSecret})
	})

	// Delete (deactivate) an outbound webhook endpoint
	r.DELETE("/v1/tenant-webhooks/:id", adminAuthMiddleware(rdb), requirePerm(sqlDB(appDB), "webhooks"), func(c *gin.Context) {
		id := c.Param("id")
		if appDB != nil {
			_, _ = appDB.ExecContext(c.Request.Context(),
				`DELETE FROM tenant_webhooks WHERE id = $1`, id)
		}
		c.JSON(http.StatusOK, gin.H{"status": "deleted"})
	})

	// ----------------------------------------------------
	// EVENT ENDPOINTS — unified outbound + read API
	// Rate limits enforced: SynCal tenant limits (middleware) AND
	// per-tenant per-provider provider quotas (before each provider call).
	// ----------------------------------------------------

	// POST /v1/calendars/:id/events — enqueue a create-event job → 202 Accepted.
	// The outbound worker drains the queue, enforces provider rate limits, and
	// calls the provider API asynchronously.
	tenantProtected.POST("/calendars/:id/events", func(c *gin.Context) {
		calendarID := c.Param("id")
		tenantID := c.GetString("tenant_id")

		var req syncalEventRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		if req.EndTime.Before(req.StartTime) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "end_time must be after start_time"})
			return
		}

		cm, err := lookupCalendarMeta(c.Request.Context(), sqlDB(appDB), calendarID, tenantID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if cm.syncDirection == "inbound" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "tenant→CalSync writes are disabled for this calendar (sync_direction='inbound'); set to 'outbound' or 'both' to enable"})
			return
		}
		if cm.provider == "ical" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "iCal feeds are read-only"})
			return
		}
		if cm.provider == "caldav" {
			c.JSON(http.StatusNotImplemented, gin.H{"error": "CalDAV write support is not yet available"})
			return
		}

		jobID := uuid.New().String()
		attendees := make([]queue.OutboundAttendee, len(req.Attendees))
		for i, a := range req.Attendees {
			attendees[i] = queue.OutboundAttendee{Email: a.Email, Name: a.Name}
		}
		msg := queue.OutboundEventMessage{
			JobID:              jobID,
			Operation:          queue.OpCreate,
			TenantID:           tenantID,
			CalendarID:         calendarID,
			ProviderCalendarID: cm.providerCalendarID,
			AccountID:          cm.accountID,
			Provider:           cm.provider,
			UserID:             cm.email,
			EnqueuedAt:         time.Now().UTC(),
			Payload: &queue.OutboundEventPayload{
				Title:          req.Title,
				Description:    req.Description,
				Location:       req.Location,
				StartTime:      req.StartTime,
				EndTime:        req.EndTime,
				Timezone:       req.Timezone,
				RecurrenceRule: req.RecurrenceRule,
				Transparency:   req.Transparency,
				Status:         req.Status,
				Attendees:      attendees,
			},
		}
		if err := queue.PublishOutboundEvent(c.Request.Context(), rdb, msg); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to enqueue event job: " + err.Error()})
			return
		}

		c.JSON(http.StatusAccepted, gin.H{
			"job_id":      jobID,
			"calendar_id": calendarID,
			"provider":    cm.provider,
			"operation":   "create",
			"status":      "queued",
			"message":     "Event creation queued. The worker will push to the provider calendar while honouring rate limits.",
		})
	})

	// PATCH /v1/calendars/:id/events/:eventId — enqueue an update-event job → 202 Accepted.
	tenantProtected.PATCH("/calendars/:id/events/:eventId", func(c *gin.Context) {
		calendarID := c.Param("id")
		syncalEventID := c.Param("eventId")
		tenantID := c.GetString("tenant_id")

		var req syncalEventRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}

		cm, err := lookupCalendarMeta(c.Request.Context(), sqlDB(appDB), calendarID, tenantID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if cm.syncDirection == "inbound" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "tenant→CalSync writes are disabled for this calendar (sync_direction='inbound'); set to 'outbound' or 'both' to enable"})
			return
		}

		// Resolve the provider event ID from our DB so the worker can call the provider.
		var providerEventID string
		if sqlDB(appDB) != nil {
			_ = sqlDB(appDB).QueryRowContext(c.Request.Context(),
				`SELECT provider_event_id FROM events WHERE id = $1 AND calendar_id = $2`,
				syncalEventID, calendarID,
			).Scan(&providerEventID)
		}
		if providerEventID == "" {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}

		jobID := uuid.New().String()
		attendees := make([]queue.OutboundAttendee, len(req.Attendees))
		for i, a := range req.Attendees {
			attendees[i] = queue.OutboundAttendee{Email: a.Email, Name: a.Name}
		}
		msg := queue.OutboundEventMessage{
			JobID:              jobID,
			Operation:          queue.OpUpdate,
			TenantID:           tenantID,
			CalendarID:         calendarID,
			ProviderCalendarID: cm.providerCalendarID,
			AccountID:          cm.accountID,
			Provider:           cm.provider,
			UserID:             cm.email,
			EventID:            syncalEventID,
			ProviderEventID:    providerEventID,
			EnqueuedAt:         time.Now().UTC(),
			Payload: &queue.OutboundEventPayload{
				Title:          req.Title,
				Description:    req.Description,
				Location:       req.Location,
				StartTime:      req.StartTime,
				EndTime:        req.EndTime,
				Timezone:       req.Timezone,
				RecurrenceRule: req.RecurrenceRule,
				Transparency:   req.Transparency,
				Status:         req.Status,
				Attendees:      attendees,
			},
		}
		if err := queue.PublishOutboundEvent(c.Request.Context(), rdb, msg); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to enqueue event job: " + err.Error()})
			return
		}

		c.JSON(http.StatusAccepted, gin.H{
			"job_id":            jobID,
			"id":                syncalEventID,
			"calendar_id":       calendarID,
			"provider_event_id": providerEventID,
			"provider":          cm.provider,
			"operation":         "update",
			"status":            "queued",
			"message":           "Event update queued. The worker will push to the provider calendar while honouring rate limits.",
		})
	})

	// DELETE /v1/calendars/:id/events/:eventId — enqueue a delete-event job → 202 Accepted.
	tenantProtected.DELETE("/calendars/:id/events/:eventId", func(c *gin.Context) {
		calendarID := c.Param("id")
		syncalEventID := c.Param("eventId")
		tenantID := c.GetString("tenant_id")

		cm, err := lookupCalendarMeta(c.Request.Context(), sqlDB(appDB), calendarID, tenantID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		if cm.syncDirection == "inbound" {
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "tenant→CalSync writes are disabled for this calendar (sync_direction='inbound'); set to 'outbound' or 'both' to enable"})
			return
		}

		var providerEventID string
		if sqlDB(appDB) != nil {
			_ = sqlDB(appDB).QueryRowContext(c.Request.Context(),
				`SELECT provider_event_id FROM events WHERE id = $1 AND calendar_id = $2`,
				syncalEventID, calendarID,
			).Scan(&providerEventID)
		}
		if providerEventID == "" {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}

		jobID := uuid.New().String()
		msg := queue.OutboundEventMessage{
			JobID:              jobID,
			Operation:          queue.OpDelete,
			TenantID:           tenantID,
			CalendarID:         calendarID,
			ProviderCalendarID: cm.providerCalendarID,
			AccountID:          cm.accountID,
			Provider:           cm.provider,
			UserID:             cm.email,
			EventID:            syncalEventID,
			ProviderEventID:    providerEventID,
			EnqueuedAt:         time.Now().UTC(),
		}
		if err := queue.PublishOutboundEvent(c.Request.Context(), rdb, msg); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to enqueue event job: " + err.Error()})
			return
		}

		c.JSON(http.StatusAccepted, gin.H{
			"job_id":            jobID,
			"id":                syncalEventID,
			"calendar_id":       calendarID,
			"provider_event_id": providerEventID,
			"provider":          cm.provider,
			"operation":         "delete",
			"status":            "queued",
			"message":           "Event deletion queued. The worker will remove from the provider calendar while honouring rate limits.",
		})
	})

	// GET /v1/calendars/:id/events — list events.
	// Query params:
	//   time_min  — ISO 8601 lower bound (optional; omit for all future)
	//   time_max  — ISO 8601 upper bound (optional)
	//   live      — "true" to fetch fresh from provider instead of DB cache
	tenantProtected.GET("/calendars/:id/events", func(c *gin.Context) {
		calendarID := c.Param("id")
		tenantID := c.GetString("tenant_id")
		timeMin := c.Query("time_min")
		timeMax := c.Query("time_max")
		live := c.Query("live") == "true"

		cc, err := resolveCalendarCtx(c.Request.Context(), sqlDB(appDB), rdb, calendarID, tenantID, platformDefaults)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}

		if live {
			// Enforce provider quota before calling the provider.
			if err := ratelimit.CheckProviderQuota(rdb, sqlDB(appDB), cc.provider, tenantID, cc.accountID, ""); err != nil {
				c.JSON(http.StatusTooManyRequests, gin.H{"error": err.Error()})
				return
			}

			// Default time_min to now when fetching live if not provided.
			if timeMin == "" {
				timeMin = time.Now().UTC().Format(time.RFC3339)
			}
			if timeMax == "" {
				timeMax = time.Now().UTC().Add(30 * 24 * time.Hour).Format(time.RFC3339)
			}

			switch cc.provider {
			case "google":
				resp, err := providers.NewGoogleClient(cc.accessToken).ListEventsTimeRange(c.Request.Context(), cc.providerCalendarID, timeMin, timeMax)
				if err != nil {
					c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
					return
				}
				// Upsert into DB for future cache hits.
				for _, item := range resp.Items {
					if item.Status == "cancelled" {
						if appDB != nil {
							_, _ = appDB.ExecContext(c.Request.Context(),
								`DELETE FROM events WHERE calendar_id = $1 AND provider_event_id = $2`, calendarID, item.ID)
						}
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
					rrule := ""
					if len(item.Recurrence) > 0 {
						rrule = item.Recurrence[0]
					}
					tz := item.Start.TimeZone
					if tz == "" {
						tz = "UTC"
					}
					if eventID, err := upsertEventRow(c.Request.Context(), sqlDB(appDB),
						calendarID, item.ID, item.Summary, item.Description, item.Location,
						start, end, tz, "confirmed", item.Transparency, rrule, item.ETag,
						cc.syncDirection,
					); err == nil && cc.syncDirection != models.SyncDirectionOutbound {
						go webhooks.EventInboundPendingAck(sqlDB(appDB), cc.tenantID, calendarID, eventID, item.ID)
					}
				}
			case "outlook":
				resp, err := providers.NewOutlookClient(cc.accessToken).ListEventsTimeRange(c.Request.Context(), cc.email, cc.providerCalendarID, timeMin, timeMax)
				if err != nil {
					c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
					return
				}
				for _, item := range resp.Value {
					if item.IsCancelled {
						if appDB != nil {
							_, _ = appDB.ExecContext(c.Request.Context(),
								`DELETE FROM events WHERE calendar_id = $1 AND provider_event_id = $2`, calendarID, item.ID)
						}
						continue
					}
					transparency := "opaque"
					if item.ShowAs == "free" {
						transparency = "transparent"
					}
					tz := item.Start.TimeZone
					if tz == "" {
						tz = "UTC"
					}
					if eventID, err := upsertEventRow(c.Request.Context(), sqlDB(appDB),
						calendarID, item.ID, item.Subject, item.BodyPreview, item.Location.DisplayName,
						item.Start.DateTime, item.End.DateTime, tz, "confirmed", transparency, "", item.ChangeKey,
						cc.syncDirection,
					); err == nil && cc.syncDirection != models.SyncDirectionOutbound {
						go webhooks.EventInboundPendingAck(sqlDB(appDB), cc.tenantID, calendarID, eventID, item.ID)
					}
				}
			}
		}

		// Serve from DB (either freshly populated above or from previous syncs).
		if sqlDB(appDB) == nil {
			c.JSON(http.StatusOK, gin.H{"events": []any{}, "calendar_id": calendarID})
			return
		}

		query := `
			SELECT id, calendar_id, provider_event_id, title,
			       COALESCE(description,''), COALESCE(location,''),
			       start_time, end_time, timezone, status, transparency,
			       COALESCE(recurrence_rule,''), COALESCE(etag,''),
			       COALESCE(sync_state,'synced'),
			       created_at, updated_at
			FROM events
			WHERE calendar_id = $1 AND status != 'cancelled'`
		args := []any{calendarID}

		if timeMin != "" {
			query += fmt.Sprintf(" AND start_time >= $%d", len(args)+1)
			args = append(args, timeMin)
		}
		if timeMax != "" {
			query += fmt.Sprintf(" AND end_time <= $%d", len(args)+1)
			args = append(args, timeMax)
		}
		query += " ORDER BY start_time ASC LIMIT 500"

		rows, err := sqlDB(appDB).QueryContext(c.Request.Context(), query, args...)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var events []syncalEventRow
		for rows.Next() {
			var ev syncalEventRow
			ev.Provider = cc.provider
			if err := rows.Scan(
				&ev.ID, &ev.CalendarID, &ev.ProviderEventID, &ev.Title,
				&ev.Description, &ev.Location,
				&ev.StartTime, &ev.EndTime, &ev.Timezone, &ev.Status, &ev.Transparency,
				&ev.RecurrenceRule, &ev.ETag,
				&ev.SyncState,
				&ev.CreatedAt, &ev.UpdatedAt,
			); err != nil {
				continue
			}
			ev.ProviderStart = ev.StartTime
			ev.ProviderEnd = ev.EndTime
			events = append(events, ev)
		}
		if events == nil {
			events = []syncalEventRow{}
		}

		c.JSON(http.StatusOK, gin.H{
			"calendar_id": calendarID,
			"provider":    cc.provider,
			"count":       len(events),
			"events":      events,
		})
	})

	// GET /v1/calendars/:id/events/:eventId — fetch a single event by its SynCal ID.
	tenantProtected.GET("/calendars/:id/events/:eventId", func(c *gin.Context) {
		calendarID := c.Param("id")
		syncalEventID := c.Param("eventId")
		tenantID := c.GetString("tenant_id")

		cc, err := resolveCalendarCtx(c.Request.Context(), sqlDB(appDB), rdb, calendarID, tenantID, platformDefaults)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}

		if sqlDB(appDB) == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		var ev syncalEventRow
		ev.Provider = cc.provider
		err = sqlDB(appDB).QueryRowContext(c.Request.Context(), `
			SELECT id, calendar_id, provider_event_id, title,
			       COALESCE(description,''), COALESCE(location,''),
			       start_time, end_time, timezone, status, transparency,
			       COALESCE(recurrence_rule,''), COALESCE(etag,''),
			       COALESCE(sync_state,'synced'),
			       created_at, updated_at
			FROM events
			WHERE id = $1 AND calendar_id = $2
		`, syncalEventID, calendarID).Scan(
			&ev.ID, &ev.CalendarID, &ev.ProviderEventID, &ev.Title,
			&ev.Description, &ev.Location,
			&ev.StartTime, &ev.EndTime, &ev.Timezone, &ev.Status, &ev.Transparency,
			&ev.RecurrenceRule, &ev.ETag,
			&ev.SyncState,
			&ev.CreatedAt, &ev.UpdatedAt,
		)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found"})
			return
		}
		ev.ProviderStart = ev.StartTime
		ev.ProviderEnd = ev.EndTime

		c.JSON(http.StatusOK, ev)
	})

	// GET /v1/calendars/:id/conflicts — list events in conflict state for a calendar.
	tenantProtected.GET("/calendars/:id/conflicts", func(c *gin.Context) {
		calendarID := c.Param("id")
		tenantID := c.GetString("tenant_id")

		// Verify calendar belongs to tenant without refreshing access token.
		var exists bool
		err := sqlDB(appDB).QueryRowContext(c.Request.Context(), `
			SELECT EXISTS(
				SELECT 1 FROM calendars c
				JOIN accounts a ON c.account_id = a.id
				WHERE c.id = $1 AND a.tenant_id = $2
			)`, calendarID, tenantID,
		).Scan(&exists)
		if err != nil || !exists {
			c.JSON(http.StatusNotFound, gin.H{"error": "calendar not found or access denied"})
			return
		}

		rows, err := sqlDB(appDB).QueryContext(c.Request.Context(), `
			SELECT id, calendar_id, provider_event_id,
			       COALESCE(title,''), COALESCE(description,''), COALESCE(location,''),
			       start_time, end_time, timezone, status, transparency,
			       COALESCE(recurrence_rule,''), COALESCE(etag,''),
			       COALESCE(sync_state,'conflict'),
			       created_at, updated_at
			FROM events
			WHERE calendar_id = $1 AND sync_state = 'conflict'
			ORDER BY start_time ASC
		`, calendarID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var conflicts []syncalEventRow
		for rows.Next() {
			var ev syncalEventRow
			if err := rows.Scan(
				&ev.ID, &ev.CalendarID, &ev.ProviderEventID,
				&ev.Title, &ev.Description, &ev.Location,
				&ev.StartTime, &ev.EndTime, &ev.Timezone, &ev.Status, &ev.Transparency,
				&ev.RecurrenceRule, &ev.ETag,
				&ev.SyncState,
				&ev.CreatedAt, &ev.UpdatedAt,
			); err != nil {
				continue
			}
			conflicts = append(conflicts, ev)
		}
		if conflicts == nil {
			conflicts = []syncalEventRow{}
		}
		c.JSON(http.StatusOK, gin.H{
			"calendar_id": calendarID,
			"count":       len(conflicts),
			"conflicts":   conflicts,
		})
	})

	// POST /v1/calendars/:id/events/:eventId/resolve — resolve a conflicted event.
	// Body: { "strategy": "provider_wins" | "local_wins" | "last_write_wins" | "manual" }
	//
	//   provider_wins    — accept provider version; aligns last_outbound_hash → last_inbound_hash.
	//   local_wins       — enqueue outbound push; state → pending_outbound.
	//   last_write_wins  — compare last_inbound_at vs last_outbound_at; applies newer side.
	//   manual           — return diff without resolving; keeps sync_state = conflict.
	tenantProtected.POST("/calendars/:id/events/:eventId/resolve", func(c *gin.Context) {
		calendarID := c.Param("id")
		eventID := c.Param("eventId")
		tenantID := c.GetString("tenant_id")

		var body struct {
			Strategy string `json:"strategy" binding:"required"`
		}
		if err := c.ShouldBindJSON(&body); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "strategy is required (provider_wins | local_wins | last_write_wins | manual)"})
			return
		}
		validStrategies := map[string]bool{
			"provider_wins": true, "local_wins": true, "last_write_wins": true, "manual": true,
		}
		if !validStrategies[body.Strategy] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "strategy must be provider_wins, local_wins, last_write_wins, or manual"})
			return
		}

		// Load event + calendar meta in one query.
		var ev syncalEventRow
		var lastInboundHash, lastOutboundHash sql.NullString
		var lastInboundAt, lastOutboundAt sql.NullTime
		var calMeta calendarMeta
		err := sqlDB(appDB).QueryRowContext(c.Request.Context(), `
			SELECT e.id, e.calendar_id, e.provider_event_id,
			       COALESCE(e.title,''), COALESCE(e.description,''), COALESCE(e.location,''),
			       e.start_time, e.end_time, COALESCE(e.timezone,'UTC'), e.status, e.transparency,
			       COALESCE(e.recurrence_rule,''), COALESCE(e.etag,''),
			       COALESCE(e.sync_state,'conflict'), e.created_at, e.updated_at,
			       e.last_inbound_hash, e.last_outbound_hash,
			       e.last_inbound_at, e.last_outbound_at,
			       c.provider_calendar_id, a.provider, a.email, a.id, c.sync_direction
			FROM events e
			JOIN calendars c ON e.calendar_id = c.id
			JOIN accounts a ON c.account_id = a.id
			WHERE e.id = $1 AND e.calendar_id = $2 AND a.tenant_id = $3
		`, eventID, calendarID, tenantID).Scan(
			&ev.ID, &ev.CalendarID, &ev.ProviderEventID,
			&ev.Title, &ev.Description, &ev.Location,
			&ev.StartTime, &ev.EndTime, &ev.Timezone, &ev.Status, &ev.Transparency,
			&ev.RecurrenceRule, &ev.ETag,
			&ev.SyncState, &ev.CreatedAt, &ev.UpdatedAt,
			&lastInboundHash, &lastOutboundHash,
			&lastInboundAt, &lastOutboundAt,
			&calMeta.providerCalendarID, &calMeta.provider, &calMeta.email, &calMeta.accountID, &calMeta.syncDirection,
		)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found or access denied"})
			return
		}
		if ev.SyncState != "conflict" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "event is not in conflict state"})
			return
		}

		// For last_write_wins, resolve to provider_wins or local_wins before the switch.
		effectiveStrategy := body.Strategy
		if body.Strategy == "last_write_wins" {
			// When timestamps are unavailable, default to provider_wins (safe).
			if !lastInboundAt.Valid || !lastOutboundAt.Valid {
				effectiveStrategy = "provider_wins"
			} else if lastInboundAt.Time.After(lastOutboundAt.Time) {
				effectiveStrategy = "provider_wins"
			} else {
				effectiveStrategy = "local_wins"
			}
		}

		switch effectiveStrategy {
		case "provider_wins":
			_, err = sqlDB(appDB).ExecContext(c.Request.Context(), `
				UPDATE events
				SET last_outbound_hash = last_inbound_hash,
				    sync_state         = $1,
				    updated_at         = NOW()
				WHERE id = $2
			`, models.SyncStateSynced, eventID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}

		case "local_wins":
			attendeeRows, _ := sqlDB(appDB).QueryContext(c.Request.Context(),
				`SELECT email, COALESCE(name,'') FROM attendees WHERE event_id = $1`, eventID)
			var attendees []queue.OutboundAttendee
			if attendeeRows != nil {
				for attendeeRows.Next() {
					var email, name string
					if attendeeRows.Scan(&email, &name) == nil {
						attendees = append(attendees, queue.OutboundAttendee{Email: email, Name: name})
					}
				}
				attendeeRows.Close()
			}

			jobID := fmt.Sprintf("%s-resolve-%d", eventID[:8], time.Now().UnixNano())
			msg := queue.OutboundEventMessage{
				JobID:              jobID,
				Operation:          queue.OpUpdate,
				TenantID:           tenantID,
				CalendarID:         calendarID,
				ProviderCalendarID: calMeta.providerCalendarID,
				AccountID:          calMeta.accountID,
				Provider:           calMeta.provider,
				UserID:             calMeta.email,
				EventID:            eventID,
				ProviderEventID:    ev.ProviderEventID,
				EnqueuedAt:         time.Now().UTC(),
				Payload: &queue.OutboundEventPayload{
					Title:          ev.Title,
					Description:    ev.Description,
					Location:       ev.Location,
					StartTime:      ev.StartTime,
					EndTime:        ev.EndTime,
					Timezone:       ev.Timezone,
					Status:         ev.Status,
					Transparency:   ev.Transparency,
					RecurrenceRule: ev.RecurrenceRule,
					Attendees:      attendees,
				},
			}
			if err := queue.PublishOutboundEvent(c.Request.Context(), rdb, msg); err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to enqueue resolution job: " + err.Error()})
				return
			}
			_, _ = sqlDB(appDB).ExecContext(c.Request.Context(), `
				UPDATE events SET sync_state = $1, updated_at = NOW() WHERE id = $2
			`, models.SyncStatePendingOutbound, eventID)

		case "manual":
			// Surface the diff without resolving. The event stays in conflict state.
			// Tenant must follow up with provider_wins or local_wins.
			c.JSON(http.StatusOK, gin.H{
				"event_id":  eventID,
				"strategy":  body.Strategy,
				"sync_state": models.SyncStateConflict,
				"diff": gin.H{
					"local_version": gin.H{
						"hash":       lastOutboundHash.String,
						"updated_at": lastOutboundAt.Time,
					},
					"provider_version": gin.H{
						"hash":       lastInboundHash.String,
						"updated_at": lastInboundAt.Time,
					},
					"current_event": ev,
				},
			})
			return
		}

		// Recompute conflict_count for the calendar.
		_, _ = sqlDB(appDB).ExecContext(c.Request.Context(), `
			UPDATE calendars SET conflict_count = (
				SELECT COUNT(*) FROM events WHERE calendar_id = $1 AND sync_state = 'conflict'
			) WHERE id = $1
		`, calendarID)

		finalState := models.SyncStateSynced
		if effectiveStrategy == "local_wins" {
			finalState = models.SyncStatePendingOutbound
		}
		c.JSON(http.StatusOK, gin.H{
			"event_id":         eventID,
			"strategy":         body.Strategy,
			"effective_strategy": effectiveStrategy,
			"sync_state":       finalState,
		})
	})

	// GET /v1/calendars/:id/pending — list events in pending_inbound state.
	tenantProtected.GET("/calendars/:id/pending", func(c *gin.Context) {
		calendarID := c.Param("id")
		tenantID := c.GetString("tenant_id")

		var exists bool
		err := sqlDB(appDB).QueryRowContext(c.Request.Context(), `
			SELECT EXISTS(
				SELECT 1 FROM calendars c
				JOIN accounts a ON c.account_id = a.id
				WHERE c.id = $1 AND a.tenant_id = $2
			)`, calendarID, tenantID,
		).Scan(&exists)
		if err != nil || !exists {
			c.JSON(http.StatusNotFound, gin.H{"error": "calendar not found or access denied"})
			return
		}

		rows, err := sqlDB(appDB).QueryContext(c.Request.Context(), `
			SELECT id, calendar_id, provider_event_id,
			       COALESCE(title,''), COALESCE(description,''), COALESCE(location,''),
			       start_time, end_time, timezone, status, transparency,
			       COALESCE(recurrence_rule,''), COALESCE(etag,''),
			       COALESCE(sync_state,'pending_inbound'),
			       created_at, updated_at
			FROM events
			WHERE calendar_id = $1 AND sync_state = 'pending_inbound'
			ORDER BY start_time ASC
		`, calendarID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		var pending []syncalEventRow
		for rows.Next() {
			var ev syncalEventRow
			if err := rows.Scan(
				&ev.ID, &ev.CalendarID, &ev.ProviderEventID,
				&ev.Title, &ev.Description, &ev.Location,
				&ev.StartTime, &ev.EndTime, &ev.Timezone, &ev.Status, &ev.Transparency,
				&ev.RecurrenceRule, &ev.ETag,
				&ev.SyncState,
				&ev.CreatedAt, &ev.UpdatedAt,
			); err != nil {
				continue
			}
			pending = append(pending, ev)
		}
		if pending == nil {
			pending = []syncalEventRow{}
		}
		c.JSON(http.StatusOK, gin.H{
			"calendar_id": calendarID,
			"count":       len(pending),
			"pending":     pending,
		})
	})

	// POST /v1/calendars/:id/events/:eventId/ack — acknowledge an inbound event change.
	// Transitions sync_state from pending_inbound → synced. The tenant calls this after
	// processing the event.inbound.pending_ack webhook to confirm receipt.
	tenantProtected.POST("/calendars/:id/events/:eventId/ack", func(c *gin.Context) {
		calendarID := c.Param("id")
		eventID := c.Param("eventId")
		tenantID := c.GetString("tenant_id")

		var syncState string
		err := sqlDB(appDB).QueryRowContext(c.Request.Context(), `
			SELECT e.sync_state
			FROM events e
			JOIN calendars c ON e.calendar_id = c.id
			JOIN accounts a ON c.account_id = a.id
			WHERE e.id = $1 AND e.calendar_id = $2 AND a.tenant_id = $3
		`, eventID, calendarID, tenantID).Scan(&syncState)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "event not found or access denied"})
			return
		}
		if syncState != models.SyncStatePendingInbound {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("event is not in pending_inbound state (current: %s)", syncState)})
			return
		}

		_, err = sqlDB(appDB).ExecContext(c.Request.Context(), `
			UPDATE events
			SET sync_state = $1, updated_at = NOW()
			WHERE id = $2
		`, models.SyncStateSynced, eventID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"event_id":   eventID,
			"sync_state": models.SyncStateSynced,
		})
	})

	// GET /v1/tenants/metrics/sync — per-tenant sync-health dashboard.
	// Returns conflict_count, pending_inbound_count, events_synced_24h,
	// sync-lag percentiles, conflict alert flag, and tier RPM limits.
	tenantProtected.GET("/tenants/metrics/sync", func(c *gin.Context) {
		tenantID := c.GetString("tenant_id")
		mdb := sqlDB(appDB)

		var conflictCount, pendingInboundCount, eventsSynced24h int
		_ = mdb.QueryRowContext(c.Request.Context(), `
			SELECT COALESCE(SUM(c.conflict_count), 0)
			FROM calendars c
			JOIN accounts a ON c.account_id = a.id
			WHERE a.tenant_id = $1
		`, tenantID).Scan(&conflictCount)

		_ = mdb.QueryRowContext(c.Request.Context(), `
			SELECT COUNT(*)
			FROM events e
			JOIN calendars c ON e.calendar_id = c.id
			JOIN accounts a ON c.account_id = a.id
			WHERE a.tenant_id = $1 AND e.sync_state = 'pending_inbound'
		`, tenantID).Scan(&pendingInboundCount)

		_ = mdb.QueryRowContext(c.Request.Context(), `
			SELECT COALESCE(SUM(sl.events_synced), 0)
			FROM sync_logs sl
			JOIN calendars c ON sl.calendar_id = c.id
			JOIN accounts a ON c.account_id = a.id
			WHERE a.tenant_id = $1
			  AND sl.created_at > NOW() - INTERVAL '24 hours'
			  AND sl.status = 'success'
		`, tenantID).Scan(&eventsSynced24h)

		// Sync lag: age of events still awaiting tenant ACK (pending_inbound).
		var syncLagP50Ms, syncLagP95Ms float64
		_ = mdb.QueryRowContext(c.Request.Context(), `
			SELECT
				COALESCE(PERCENTILE_CONT(0.50) WITHIN GROUP (
					ORDER BY EXTRACT(EPOCH FROM (NOW() - e.last_inbound_at)) * 1000), 0),
				COALESCE(PERCENTILE_CONT(0.95) WITHIN GROUP (
					ORDER BY EXTRACT(EPOCH FROM (NOW() - e.last_inbound_at)) * 1000), 0)
			FROM events e
			JOIN calendars c ON e.calendar_id = c.id
			JOIN accounts a ON c.account_id = a.id
			WHERE a.tenant_id = $1
			  AND e.sync_state = 'pending_inbound'
			  AND e.last_inbound_at IS NOT NULL
		`, tenantID).Scan(&syncLagP50Ms, &syncLagP95Ms)

		// Tier limits for the first active provider on this tenant.
		var tierLimits map[string]int
		var bootstrapped bool
		var firstProvider string
		_ = mdb.QueryRowContext(c.Request.Context(), `
			SELECT a.provider, COALESCE(c.bootstrapped, false)
			FROM calendars c
			JOIN accounts a ON c.account_id = a.id
			WHERE a.tenant_id = $1
			LIMIT 1
		`, tenantID).Scan(&firstProvider, &bootstrapped)
		if firstProvider != "" {
			totalRPM := ratelimit.GetTenantTotalRPM(rdb, mdb, firstProvider, tenantID)
			tierLimits = ratelimit.TierLimits(totalRPM, bootstrapped)
		}

		const conflictAlertThreshold = 50
		c.JSON(http.StatusOK, gin.H{
			"conflict_count":        conflictCount,
			"pending_inbound_count": pendingInboundCount,
			"events_synced_24h":     eventsSynced24h,
			"sync_lag_p50_ms":       syncLagP50Ms,
			"sync_lag_p95_ms":       syncLagP95Ms,
			"conflict_alert":        conflictCount >= conflictAlertThreshold,
			"tier_limits":           tierLimits,
		})
	})

	// GET /v1/users/:userId/calendars — list all calendars for a user's connected accounts.
	// :userId is the entity_id the tenant assigned during OAuth or token import.
	tenantProtected.GET("/users/:userId/calendars", func(c *gin.Context) {
		userID := c.Param("userId")
		tenantID := c.GetString("tenant_id")
		if appDB == nil {
			c.JSON(http.StatusOK, []gin.H{})
			return
		}

		rows, err := sqlDB(appDB).QueryContext(c.Request.Context(), `
			SELECT c.id, c.name, c.provider_calendar_id, c.sync_direction,
			       c.is_primary, c.is_read_only, c.bootstrapped, c.conflict_count,
			       c.created_at, c.updated_at,
			       a.id AS account_id, a.provider, a.email, a.status
			FROM calendars c
			JOIN accounts a ON c.account_id = a.id
			WHERE a.entity_id = $1 AND a.tenant_id = $2
			ORDER BY a.provider, c.is_primary DESC, c.name
		`, userID, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		defer rows.Close()

		type calendarEntry struct {
			ID                 string    `json:"id"`
			Name               string    `json:"name"`
			ProviderCalendarID string    `json:"provider_calendar_id"`
			SyncDirection      string    `json:"sync_direction"`
			IsPrimary          bool      `json:"is_primary"`
			IsReadOnly         bool      `json:"is_read_only"`
			Bootstrapped       bool      `json:"bootstrapped"`
			ConflictCount      int       `json:"conflict_count"`
			CreatedAt          time.Time `json:"created_at"`
			UpdatedAt          time.Time `json:"updated_at"`
			AccountID          string    `json:"account_id"`
			Provider           string    `json:"provider"`
			Email              string    `json:"email"`
			AccountStatus      string    `json:"account_status"`
		}

		var calendars []calendarEntry
		for rows.Next() {
			var e calendarEntry
			if err := rows.Scan(
				&e.ID, &e.Name, &e.ProviderCalendarID, &e.SyncDirection,
				&e.IsPrimary, &e.IsReadOnly, &e.Bootstrapped, &e.ConflictCount,
				&e.CreatedAt, &e.UpdatedAt,
				&e.AccountID, &e.Provider, &e.Email, &e.AccountStatus,
			); err != nil {
				continue
			}
			calendars = append(calendars, e)
		}
		if calendars == nil {
			calendars = []calendarEntry{}
		}
		c.JSON(http.StatusOK, gin.H{
			"user_id":   userID,
			"count":     len(calendars),
			"calendars": calendars,
		})
	})

	// PATCH /v1/calendars/:id/sync-direction — set the sync direction for a calendar.
	// Body: { "sync_direction": "inbound" | "outbound" | "both" }
	tenantProtected.PATCH("/calendars/:id/sync-direction", func(c *gin.Context) {
		calendarID := c.Param("id")
		tenantID := c.GetString("tenant_id")

		var req struct {
			Direction string `json:"sync_direction" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		valid := map[string]bool{"inbound": true, "outbound": true, "both": true}
		if !valid[req.Direction] {
			c.JSON(http.StatusBadRequest, gin.H{"error": "sync_direction must be inbound, outbound, or both"})
			return
		}
		if appDB == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		res, err := sqlDB(appDB).ExecContext(c.Request.Context(), `
			UPDATE calendars SET sync_direction = $1, updated_at = NOW()
			WHERE id = $2
			  AND account_id IN (SELECT id FROM accounts WHERE tenant_id = $3)
		`, req.Direction, calendarID, tenantID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			c.JSON(http.StatusNotFound, gin.H{"error": "calendar not found or access denied"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"calendar_id":    calendarID,
			"sync_direction": req.Direction,
		})
	})

	// GET /v1/calendars/:id/last-synced — return the last successful inbound and outbound sync times.
	tenantProtected.GET("/calendars/:id/last-synced", func(c *gin.Context) {
		calendarID := c.Param("id")
		tenantID := c.GetString("tenant_id")
		if appDB == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}

		var exists bool
		if err := sqlDB(appDB).QueryRowContext(c.Request.Context(), `
			SELECT EXISTS(
				SELECT 1 FROM calendars c
				JOIN accounts a ON c.account_id = a.id
				WHERE c.id = $1 AND a.tenant_id = $2
			)`, calendarID, tenantID,
		).Scan(&exists); err != nil || !exists {
			c.JSON(http.StatusNotFound, gin.H{"error": "calendar not found or access denied"})
			return
		}

		var lastInbound, lastOutbound sql.NullTime
		_ = sqlDB(appDB).QueryRowContext(c.Request.Context(), `
			SELECT
				MAX(created_at) FILTER (WHERE sync_type != 'outbound' AND status = 'success'),
				MAX(created_at) FILTER (WHERE sync_type = 'outbound'  AND status = 'success')
			FROM sync_logs
			WHERE calendar_id = $1
		`, calendarID).Scan(&lastInbound, &lastOutbound)

		resp := gin.H{"calendar_id": calendarID}
		if lastInbound.Valid {
			resp["last_inbound_sync"] = lastInbound.Time.UTC().Format(time.RFC3339)
		} else {
			resp["last_inbound_sync"] = nil
		}
		if lastOutbound.Valid {
			resp["last_outbound_sync"] = lastOutbound.Time.UTC().Format(time.RFC3339)
		} else {
			resp["last_outbound_sync"] = nil
		}
		c.JSON(http.StatusOK, resp)
	})

	// ──────────────────────────────────────────────────────────────────────────
	// Admin auth & RBAC routes (Bearer token, Google OAuth for the dashboard UI)
	// ──────────────────────────────────────────────────────────────────────────

	// Ensure rbac table exists (idempotent).
	if appDB != nil {
		if _, err := appDB.DB.Exec(`
			CREATE TABLE IF NOT EXISTS rbac (
				id            SERIAL PRIMARY KEY,
				user_email    TEXT        NOT NULL,
				tenant_id     TEXT        NOT NULL,
				role          TEXT        NOT NULL DEFAULT 'user',
				permissions   TEXT[]      NOT NULL DEFAULT '{}',
				last_activity TIMESTAMPTZ,
				created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				UNIQUE (user_email, tenant_id)
			)`); err != nil {
			log.Printf("Warning: failed to ensure rbac table: %v", err)
		}
	}

	// POST /api/auth/verify — verify Google credential, enforce @appointy.com, return session token.
	r.POST("/api/auth/verify", func(c *gin.Context) {
		var req struct {
			Credential string `json:"credential"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.Credential == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "credential is required"})
			return
		}

		// Bounded timeout — the default http.Get has no deadline, so a slow or
		// unreachable Google endpoint would hang the request (and the login
		// spinner) indefinitely.
		tokenInfoClient := &http.Client{Timeout: 10 * time.Second}
		resp, err := tokenInfoClient.Get("https://oauth2.googleapis.com/tokeninfo?id_token=" + req.Credential)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": "failed to reach Google tokeninfo: " + err.Error()})
			return
		}
		defer resp.Body.Close()

		var info googleTokenInfo
		if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to parse token info: " + err.Error()})
			return
		}
		if msg := info.errorMessage(); msg != "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid Google token: " + msg})
			return
		}

		if os.Getenv("APPOINTY_ONLY_LOGIN") != "false" {
			if !strings.HasSuffix(info.Email, "@appointy.com") && info.HD != "appointy.com" {
				c.JSON(http.StatusForbidden, gin.H{"error": "access restricted to @appointy.com accounts"})
				return
			}
		}

		token, err := generateAdminToken()
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to create session"})
			return
		}

		// Use context.Background() so the Redis write is not cancelled if the
		// HTTP client disconnects before we finish — a cancelled write would leave
		// the user with a token that points to a non-existent session.
		storeAdminSession(context.Background(), rdb, token, adminSession{
			Email:   info.Email,
			Name:    info.Name,
			Picture: info.Picture,
			Expiry:  time.Now().Add(24 * time.Hour),
		})

		if appDB != nil {
			appDB.DB.Exec(`UPDATE rbac SET last_activity = NOW() WHERE user_email = $1`, info.Email)

			// Auto-grant global admin on first login if no admin exists yet.
			// Eliminates the WelcomePage "no access" screen for new installs.
			var adminCount int
			appDB.DB.QueryRowContext(context.Background(),
				`SELECT COUNT(*) FROM rbac WHERE role = 'admin'`).Scan(&adminCount)
			if adminCount == 0 {
				allPerms := stringArray([]string{
					"sla", "slo", "activity", "accounts", "providers",
					"console", "webhooks", "dlq", "people", "admin",
				})
				appDB.DB.ExecContext(context.Background(), `
					INSERT INTO rbac (user_email, tenant_id, role, permissions, updated_at)
					VALUES ($1, '*', 'admin', $2, NOW())
					ON CONFLICT (user_email, tenant_id) DO UPDATE
					SET role = 'admin', permissions = EXCLUDED.permissions, updated_at = NOW()`,
					info.Email, allPerms)
			}
		}

		c.JSON(http.StatusOK, gin.H{
			"token":   token,
			"email":   info.Email,
			"name":    info.Name,
			"picture": info.Picture,
		})
	})

	// GET /api/auth/me — validate stored session, return user info.
	r.GET("/api/auth/me", func(c *gin.Context) {
		token := ginExtractBearerToken(c)
		if token == "" {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		s, ok := loadAdminSession(c.Request.Context(), rdb, token)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "session not found"})
			return
		}
		if time.Now().After(s.Expiry) {
			deleteAdminSession(c.Request.Context(), rdb, token)
			c.JSON(http.StatusUnauthorized, gin.H{"error": "session expired"})
			return
		}
		// Sliding expiration: visiting the dashboard refreshes the session so an
		// active user is never logged out for inactivity.
		refreshAdminSession(c.Request.Context(), rdb, token, s)
		c.JSON(http.StatusOK, gin.H{
			"email":   s.Email,
			"name":    s.Name,
			"picture": s.Picture,
		})
	})

	// Admin-authenticated group.
	adminAPI := r.Group("/api", adminAuthMiddleware(rdb))
	{
		// GET /api/tenants — list all tenants (mirrors /v1/tenants without API key).
		adminAPI.GET("/tenants", func(c *gin.Context) {
			if appDB == nil {
				c.JSON(http.StatusOK, []gin.H{})
				return
			}
			rows, err := appDB.DB.QueryContext(c.Request.Context(),
				`SELECT id, name, created_at FROM tenants ORDER BY created_at DESC`)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			defer rows.Close()
			type tenantRow struct {
				ID        string    `json:"id"`
				Name      string    `json:"name"`
				CreatedAt time.Time `json:"created_at"`
			}
			var list []tenantRow
			for rows.Next() {
				var t tenantRow
				if err := rows.Scan(&t.ID, &t.Name, &t.CreatedAt); err == nil {
					list = append(list, t)
				}
			}
			if list == nil {
				list = []tenantRow{}
			}
			c.JSON(http.StatusOK, list)
		})

		// GET /api/rbac?tenant_id=X — return current user's permissions for a tenant.
		// Global admins (tenant_id='*') always get full permissions regardless of tenant.
		adminAPI.GET("/rbac", func(c *gin.Context) {
			if appDB == nil {
				c.JSON(http.StatusOK, gin.H{"permissions": []string{}, "role": "user"})
				return
			}
			tenantID := c.Query("tenant_id")
			email := c.GetString("admin_email")

			// Global admin check first.
			if isGlobalAdmin(c.Request.Context(), appDB.DB, email) {
				allPerms := []string{"sla", "slo", "activity", "accounts", "providers", "console", "webhooks", "dlq", "people", "admin"}
				c.JSON(http.StatusOK, gin.H{"permissions": allPerms, "role": "admin"})
				return
			}

			var role string
			var perms []string
			err := appDB.DB.QueryRowContext(c.Request.Context(),
				`SELECT role, permissions FROM rbac WHERE user_email = $1 AND tenant_id = $2`,
				email, tenantID,
			).Scan(&role, (*stringArray)(&perms))
			if err != nil {
				c.JSON(http.StatusOK, gin.H{"permissions": []string{}, "role": "user"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"permissions": perms, "role": role})
		})

		// PUT /api/rbac?tenant_id=X — update a user's RBAC entry (admin only).
		adminAPI.PUT("/rbac", func(c *gin.Context) {
			if appDB == nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			tenantID := c.Query("tenant_id")
			currentEmail := c.GetString("admin_email")

			if !isAdminFor(c.Request.Context(), appDB.DB, currentEmail, tenantID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "admin role required"})
				return
			}

			var body struct {
				UserEmail   string   `json:"user_email"`
				Role        string   `json:"role"`
				Permissions []string `json:"permissions"`
			}
			if err := c.ShouldBindJSON(&body); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
				return
			}

			perms := stringArray(body.Permissions)
			_, err := appDB.DB.ExecContext(c.Request.Context(), `
				INSERT INTO rbac (user_email, tenant_id, role, permissions, updated_at)
				VALUES ($1, $2, $3, $4, NOW())
				ON CONFLICT (user_email, tenant_id) DO UPDATE
				SET role = EXCLUDED.role, permissions = EXCLUDED.permissions, updated_at = NOW()`,
				body.UserEmail, tenantID, body.Role, perms,
			)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})

		// GET /api/rbac/users?tenant_id=X — list users with access to a tenant,
		// always including global admins (tenant_id='*').
		adminAPI.GET("/rbac/users", requirePerm(sqlDB(appDB), "people", "admin"), func(c *gin.Context) {
			if appDB == nil {
				c.JSON(http.StatusOK, gin.H{"users": []gin.H{}, "current_user": "", "current_role": "user"})
				return
			}
			tenantID := c.Query("tenant_id")
			currentEmail := c.GetString("admin_email")

			currentRole := "user"
			if isGlobalAdmin(c.Request.Context(), appDB.DB, currentEmail) {
				currentRole = "admin"
			} else {
				appDB.DB.QueryRowContext(c.Request.Context(),
					`SELECT role FROM rbac WHERE user_email = $1 AND tenant_id = $2`,
					currentEmail, tenantID,
				).Scan(&currentRole)
			}

			// Union tenant-specific rows with global admin rows, deduplicated by email.
			rows, err := appDB.DB.QueryContext(c.Request.Context(), `
				SELECT DISTINCT ON (user_email) user_email, role, permissions, last_activity
				FROM rbac
				WHERE tenant_id = $1 OR tenant_id = '*'
				ORDER BY user_email, (CASE WHEN tenant_id = '*' THEN 0 ELSE 1 END)`,
				tenantID,
			)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			defer rows.Close()

			type userEntry struct {
				UserEmail    string     `json:"user_email"`
				Role         string     `json:"role"`
				Permissions  []string   `json:"permissions"`
				LastActivity *time.Time `json:"last_activity"`
				Name         string     `json:"name"`
				Picture      string     `json:"picture"`
				SignedIn     bool       `json:"signed_in"`
			}

			// Build a map from the DB rows first.
			userMap := make(map[string]*userEntry)
			for rows.Next() {
				var u userEntry
				var perms []string
				if err := rows.Scan(&u.UserEmail, &u.Role, (*stringArray)(&perms), &u.LastActivity); err != nil {
					continue
				}
				u.Permissions = perms
				userMap[u.UserEmail] = &u
			}

			// Enrich with live session data and add any signed-in users who have
			// no RBAC entry yet (new users pending access assignment).
			for _, s := range scanAdminSessions(c.Request.Context(), rdb) {
				if existing, ok := userMap[s.Email]; ok {
					existing.Name = s.Name
					existing.Picture = s.Picture
					existing.SignedIn = true
				} else {
					// New user — signed in but not yet assigned to any tenant.
					userMap[s.Email] = &userEntry{
						UserEmail:   s.Email,
						Role:        "pending",
						Permissions: []string{},
						Name:        s.Name,
						Picture:     s.Picture,
						SignedIn:    true,
					}
				}
			}

			users := make([]userEntry, 0, len(userMap))
			for _, u := range userMap {
				users = append(users, *u)
			}
			// Sort by email for a stable order.
			sort.Slice(users, func(i, j int) bool {
				return users[i].UserEmail < users[j].UserEmail
			})

			c.JSON(http.StatusOK, gin.H{
				"users":        users,
				"current_user": currentEmail,
				"current_role": currentRole,
			})
		})

		// GET  /api/rbac/user-tenants?user_email=X — list tenants a user has access to.
		//   Global admins get all tenants returned.
		// POST /api/rbac/user-tenants?tenant_id=X  — assign a user to a tenant (admin only).
		// DELETE /api/rbac/user-tenants?user_email=X&tenant_id=X — remove user from tenant.
		adminAPI.GET("/rbac/user-tenants", func(c *gin.Context) {
			if appDB == nil {
				c.JSON(http.StatusOK, []gin.H{})
				return
			}
			userEmail := c.Query("user_email")
			if userEmail == "" {
				userEmail = c.GetString("admin_email")
			}

			type ut struct {
				TenantID   string `json:"tenant_id"`
				TenantName string `json:"tenant_name"`
				Role       string `json:"role"`
			}

			// Global admins implicitly have access to every tenant.
			if isGlobalAdmin(c.Request.Context(), appDB.DB, userEmail) {
				rows, err := appDB.DB.QueryContext(c.Request.Context(),
					`SELECT id, name FROM tenants ORDER BY name`)
				if err != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
					return
				}
				defer rows.Close()
				var list []ut
				for rows.Next() {
					var u ut
					if err := rows.Scan(&u.TenantID, &u.TenantName); err == nil {
						u.Role = "admin"
						list = append(list, u)
					}
				}
				if list == nil {
					list = []ut{}
				}
				c.JSON(http.StatusOK, list)
				return
			}

			rows, err := appDB.DB.QueryContext(c.Request.Context(), `
				SELECT r.tenant_id, COALESCE(t.name, r.tenant_id), r.role
				FROM rbac r
				LEFT JOIN tenants t ON t.id::text = r.tenant_id
				WHERE r.user_email = $1 AND r.tenant_id != '*'
				ORDER BY t.name`, userEmail,
			)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			defer rows.Close()
			var list []ut
			for rows.Next() {
				var u ut
				if err := rows.Scan(&u.TenantID, &u.TenantName, &u.Role); err == nil {
					list = append(list, u)
				}
			}
			if list == nil {
				list = []ut{}
			}
			c.JSON(http.StatusOK, list)
		})

		adminAPI.POST("/rbac/user-tenants", func(c *gin.Context) {
			if appDB == nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			tenantID := c.Query("tenant_id")
			currentEmail := c.GetString("admin_email")

			if !isAdminFor(c.Request.Context(), appDB.DB, currentEmail, tenantID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "admin role required"})
				return
			}

			var body struct {
				UserEmail   string   `json:"user_email"`
				Role        string   `json:"role"`
				Permissions []string `json:"permissions"`
			}
			if err := c.ShouldBindJSON(&body); err != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
				return
			}
			if body.Role == "" {
				body.Role = "user"
			}

			perms := stringArray(body.Permissions)
			_, err := appDB.DB.ExecContext(c.Request.Context(), `
				INSERT INTO rbac (user_email, tenant_id, role, permissions, updated_at)
				VALUES ($1, $2, $3, $4, NOW())
				ON CONFLICT (user_email, tenant_id) DO UPDATE
				SET role = EXCLUDED.role, permissions = EXCLUDED.permissions, updated_at = NOW()`,
				body.UserEmail, tenantID, body.Role, perms,
			)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})

		adminAPI.DELETE("/rbac/user-tenants", func(c *gin.Context) {
			if appDB == nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
				return
			}
			tenantID := c.Query("tenant_id")
			userEmail := c.Query("user_email")
			currentEmail := c.GetString("admin_email")

			if !isAdminFor(c.Request.Context(), appDB.DB, currentEmail, tenantID) {
				c.JSON(http.StatusForbidden, gin.H{"error": "admin role required"})
				return
			}

			_, err := appDB.DB.ExecContext(c.Request.Context(),
				`DELETE FROM rbac WHERE user_email = $1 AND tenant_id = $2`, userEmail, tenantID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			c.JSON(http.StatusOK, gin.H{"ok": true})
		})

		// GET /api/rbac/my-access — returns whether the current user has any access
		// and lists admin contacts so a new user knows who to ask.
		adminAPI.GET("/rbac/my-access", func(c *gin.Context) {
			if appDB == nil {
				c.JSON(http.StatusOK, gin.H{"has_access": false, "admins": []gin.H{}})
				return
			}
			email := c.GetString("admin_email")

			var entryCount int
			appDB.DB.QueryRowContext(c.Request.Context(),
				`SELECT COUNT(*) FROM rbac WHERE user_email = $1`, email,
			).Scan(&entryCount)

			rows, err := appDB.DB.QueryContext(c.Request.Context(),
				`SELECT DISTINCT user_email FROM rbac WHERE role = 'admin' ORDER BY user_email`)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			defer rows.Close()

			type adminContact struct {
				Email   string `json:"email"`
				Name    string `json:"name"`
				Picture string `json:"picture"`
			}
			var admins []adminContact
			for rows.Next() {
				var ae string
				if err := rows.Scan(&ae); err != nil {
					continue
				}
				contact := adminContact{Email: ae, Name: ae}
				for _, s := range scanAdminSessions(c.Request.Context(), rdb) {
					if s.Email == ae {
						contact.Name = s.Name
						contact.Picture = s.Picture
						break
					}
				}
				admins = append(admins, contact)
			}
			if admins == nil {
				admins = []adminContact{}
			}
			c.JSON(http.StatusOK, gin.H{
				"has_access": entryCount > 0,
				"user_email": email,
				"admins":     admins,
			})
		})

	} // end adminAPI group

	// POST /api/rbac/setup-admin — unauthenticated bootstrap: grant global admin.
	// No tenant_id needed: the admin role applies across all tenants (stored as tenant_id='*').
	r.POST("/api/rbac/setup-admin", func(c *gin.Context) {
		if appDB == nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "database unavailable"})
			return
		}
		adminKey := os.Getenv("ADMIN_KEY")
		if adminKey == "" {
			c.JSON(http.StatusForbidden, gin.H{"error": "ADMIN_KEY not configured"})
			return
		}
		var body struct {
			AdminKey string `json:"admin_key"`
			Email    string `json:"email"`
		}
		if err := c.ShouldBindJSON(&body); err != nil || body.AdminKey == "" || body.Email == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "admin_key and email are required"})
			return
		}
		if body.AdminKey != adminKey {
			c.JSON(http.StatusForbidden, gin.H{"error": "invalid admin_key"})
			return
		}
		allPerms := stringArray([]string{
			"sla", "slo", "activity", "accounts", "providers",
			"console", "webhooks", "dlq", "people", "admin",
		})
		_, err := appDB.DB.ExecContext(c.Request.Context(), `
			INSERT INTO rbac (user_email, tenant_id, role, permissions, updated_at)
			VALUES ($1, '*', 'admin', $2, NOW())
			ON CONFLICT (user_email, tenant_id) DO UPDATE
			SET role = 'admin', permissions = EXCLUDED.permissions, updated_at = NOW()`,
			body.Email, allPerms,
		)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "email": body.Email, "scope": "global"})
	})

	if adminKey := os.Getenv("ADMIN_KEY"); adminKey != "" {
		log.Printf("ADMIN_KEY is set — first-admin setup available via POST /api/rbac/setup-admin")
	}

	// ── Unified graceful-shutdown context ────────────────────────────────────
	shutCtx, shutCancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer shutCancel()

	// ── Role-based startup ────────────────────────────────────────────────────
	// SYNCAL_ROLE controls which subsystems this process hosts:
	//
	//   api      — HTTP server + Cadence worker (default; safe to HPA)
	//   consumer — inbound + outbound Kafka consumers only (run as replicas=1)
	//   all      — everything (local dev / docker-compose)
	//
	// In production: set SYNCAL_ROLE=api on the scalable API Deployment and
	// SYNCAL_ROLE=consumer on a separate singleton Deployment.  This ensures
	// exactly one process reads each Kafka partition at any time.
	role := os.Getenv("SYNCAL_ROLE")
	if role == "" {
		role = "all" // backward-compatible default: run everything
	}
	log.Printf("[server] role=%s", role)

	runAPI := role == "api" || role == "all"
	runConsumers := role == "consumer" || role == "all"

	// ── Background components ─────────────────────────────────────────────────
	if runAPI {
		// Cadence workflow worker — registers and polls all workflows/activities.
		// Safe to run on every API pod; Cadence distributes task execution.
		go runCadenceWorker(shutCtx, cfg, appDB, rdb)
	}

	consumerDone := make(chan struct{})
	outboundDone := make(chan struct{})

	if runConsumers {
		// Determine which Kafka partition this pod is responsible for.
		// In a StatefulSet, the pod ordinal (0, 1, 2 …) is extracted from POD_NAME
		// ("syncal-consumer-2" → ordinal 2 → partition 2).  In non-StatefulSet
		// environments (local dev, docker-compose), the ordinal defaults to 0.
		numPartitions := getNumKafkaPartitions()
		partition := getPodPartition(numPartitions)
		log.Printf("[consumer] partition=%d numPartitions=%d", partition, numPartitions)

		// Ensure both topics have at least numPartitions partitions before reading.
		// This is idempotent: a no-op when the topic is already correctly configured.
		initCtx, initCancel := context.WithTimeout(context.Background(), 30*time.Second)
		if err := queue.EnsureTopicPartitions(initCtx, queue.WebhookTopic, numPartitions); err != nil {
			log.Printf("[consumer] WARN: could not ensure partitions for %s: %v", queue.WebhookTopic, err)
		}
		if err := queue.EnsureTopicPartitions(initCtx, queue.OutboundEventsTopic, numPartitions); err != nil {
			log.Printf("[consumer] WARN: could not ensure partitions for %s: %v", queue.OutboundEventsTopic, err)
		}
		initCancel()

		// Inbound Kafka consumer — relays webhook notifications to Cadence signals.
		// Each StatefulSet pod owns exactly one partition; no duplicate processing.
		go func() {
			defer close(consumerDone)
			runInboundConsumer(shutCtx, appDB, rdb, cadenceClient, partition)
		}()

		// Outbound Kafka consumer — starts OutboundSyncWorkflow per event.
		go func() {
			defer close(outboundDone)
			runOutboundConsumer(shutCtx, cfg, appDB, cadenceClient, partition)
		}()
	} else {
		close(consumerDone)
		close(outboundDone)
	}

	if !runAPI {
		// Consumer-only mode: no HTTP server; block until shutdown signal.
		log.Printf("[consumer] running in consumer-only mode — no HTTP server")
		<-shutCtx.Done()
		<-consumerDone
		<-outboundDone
		log.Println("[consumer] clean shutdown complete")
		return
	}

	// ── HTTP server ───────────────────────────────────────────────────────────
	apiPort := os.Getenv("PORT")
	if apiPort == "" {
		apiPort = "8080"
	}
	srv := &http.Server{Addr: ":" + apiPort, Handler: r}

	// Shut the HTTP server down once the signal fires.
	go func() {
		<-shutCtx.Done()
		stopCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(stopCtx); err != nil {
			log.Printf("[server] shutdown error: %v", err)
		}
	}()

	log.Printf("[server] :%s — role=%s", apiPort, role)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("[server] crashed: %v", err)
	}

	// Wait for background goroutines to finish draining.
	<-consumerDone
	<-outboundDone
	log.Println("[server] clean shutdown complete")
}

// ── Cadence workflow worker ───────────────────────────────────────────────────
// Registers all workflows and activities then polls Cadence for tasks.
// Runs until shutCtx is cancelled, then calls worker.Stop().
func runCadenceWorker(shutCtx context.Context, cfg *config.Config, appDB *db.DB, rdb *redis.Client) {
	if cfg.CadenceServiceAddr == "" {
		log.Println("[worker] CADENCE_SERVICE_ADDR not set — disabled")
		return
	}

	platformDefaults := map[string]auth.OAuthCredentials{
		"google":  {ClientID: cfg.Providers.GoogleClientID, ClientSecret: cfg.Providers.GoogleClientSecret},
		"outlook": {ClientID: cfg.Providers.OutlookClientID, ClientSecret: cfg.Providers.OutlookClientSecret},
	}
	act := &workflows.Activities{DB: appDB.DB, RDB: rdb, PlatformDefaults: platformDefaults}

	ch, err := tchannel.NewChannelTransport(tchannel.ServiceName("syncal-worker"))
	if err != nil {
		log.Printf("[worker] tchannel error: %v", err)
		return
	}
	dispatcher := yarpc.NewDispatcher(yarpc.Config{
		Name: "syncal-worker",
		Outbounds: yarpc.Outbounds{
			"cadence-frontend": {Unary: ch.NewSingleOutbound(cfg.CadenceServiceAddr)},
		},
	})
	if err := dispatcher.Start(); err != nil {
		log.Printf("[worker] dispatcher start error: %v", err)
		return
	}

	svc := workflowserviceclient.New(dispatcher.ClientConfig("cadence-frontend"))
	w := cadenceworker.New(svc, cfg.CadenceDomain, cfg.CadenceTaskList, cadenceworker.Options{
		MaxConcurrentDecisionTaskPollers: 10,
		MaxConcurrentActivityTaskPollers: 10,
	})

	w.RegisterWorkflow(workflows.CalendarSyncWorkflow)
	w.RegisterWorkflow(workflows.WebhookRenewalWorkflow)
	w.RegisterWorkflow(workflows.OutboundSyncWorkflow)
	w.RegisterWorkflow(workflows.RetentionCleanupWorkflow)
	w.RegisterWorkflow(workflows.HistoricalBackfillWorkflow)
	w.RegisterWorkflow(workflows.ResolveConflictWorkflow)
	w.RegisterActivityWithOptions(act.SyncCalendarMailboxActivity, activity.RegisterOptions{Name: "SyncCalendarMailboxActivity"})
	w.RegisterActivityWithOptions(act.RenewWebhookWatchActivity, activity.RegisterOptions{Name: "RenewWebhookWatchActivity"})
	w.RegisterActivityWithOptions(act.RegisterWebhookActivity, activity.RegisterOptions{Name: "RegisterWebhookActivity"})
	w.RegisterActivityWithOptions(act.HandleWatchRevocationActivity, activity.RegisterOptions{Name: "HandleWatchRevocationActivity"})
	w.RegisterActivityWithOptions(act.DeregisterWebhookActivity, activity.RegisterOptions{Name: "DeregisterWebhookActivity"})
	w.RegisterActivityWithOptions(act.ProcessOutboundEventActivity, activity.RegisterOptions{Name: "ProcessOutboundEventActivity"})
	w.RegisterActivityWithOptions(act.RetentionCleanupActivity, activity.RegisterOptions{Name: "RetentionCleanupActivity"})
	w.RegisterActivityWithOptions(act.HistoricalBackfillActivity, activity.RegisterOptions{Name: "HistoricalBackfillActivity"})
	w.RegisterActivityWithOptions(act.ResolveEventConflictActivity, activity.RegisterOptions{Name: "ResolveEventConflictActivity"})
	w.RegisterActivityWithOptions(act.GDPRExportTenantActivity, activity.RegisterOptions{Name: "GDPRExportTenantActivity"})

	if err := w.Start(); err != nil {
		log.Printf("[worker] start error: %v", err)
		return
	}
	log.Printf("[worker] started domain=%s task-list=%s", cfg.CadenceDomain, cfg.CadenceTaskList)

	<-shutCtx.Done()
	w.Stop()
	log.Println("[worker] stopped")
}

// ── Pod partition helpers ─────────────────────────────────────────────────────

// getNumKafkaPartitions reads KAFKA_PARTITIONS from the environment.
// Defaults to 1 for backward compatibility (single-partition, non-StatefulSet).
func getNumKafkaPartitions() int {
	if v := os.Getenv("KAFKA_PARTITIONS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 1
}

// getPodPartition extracts the pod ordinal from POD_NAME and maps it to a
// partition index via modulo so it stays in range even if numPartitions shrinks.
//
// POD_NAME is injected by the Kubernetes Downward API for StatefulSet pods and
// has the format "{statefulset-name}-{ordinal}" (e.g. "syncal-consumer-2").
// If POD_NAME is absent or unparseable (local dev / Deployment), ordinal = 0.
func getPodPartition(numPartitions int) int {
	podName := os.Getenv("POD_NAME")
	if podName == "" {
		return 0
	}
	idx := strings.LastIndex(podName, "-")
	if idx < 0 || idx == len(podName)-1 {
		return 0
	}
	ordinal, err := strconv.Atoi(podName[idx+1:])
	if err != nil {
		return 0
	}
	return ordinal % numPartitions
}

// ── Inbound Kafka consumer (webhook → Cadence signal relay) ──────────────────
// Reads webhook notifications from Kafka partition p and signals the matching
// CalendarSyncWorkflow. Exits when ctx is cancelled.
// isWorkflowGone returns true for permanent Cadence errors where the workflow
// no longer exists and will never exist again (e.g. calendar was deleted or
// Cadence history was purged). In that case the consumer should skip the
// message rather than retrying forever.
func isWorkflowGone(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "EntityNotExistsError") ||
		strings.Contains(msg, "workflow execution already completed") ||
		strings.Contains(msg, "domain not found")
}

func runInboundConsumer(ctx context.Context, appDB *db.DB, rdb *redis.Client, cadenceClient cadenceclient.Client, partition int) {
	processor := func(ctx context.Context, notif queue.WebhookNotification) error {
		if notif.CalendarID == "" {
			log.Printf("[consumer p%d] empty CalendarID — skipping", partition)
			return nil
		}
		workflowID := "calendar-sync-" + notif.CalendarID
		if cadenceClient == nil {
			log.Printf("[consumer p%d] Cadence unavailable — skipping signal for %s", partition, workflowID)
			return nil
		}
		if err := cadenceClient.SignalWorkflow(ctx, workflowID, "", "webhook-sync-signal", notif.EnqueuedAt); err != nil {
			if isWorkflowGone(err) {
				// Workflow is permanently gone (calendar deleted / history purged).
				// Log and skip so the consumer doesn't stall on a dead calendar.
				log.Printf("[consumer p%d] workflow %s not found — skipping (calendar may have been deleted): %v", partition, workflowID, err)
				return nil
			}
			// Transient error (Cadence down, timeout, etc.) — return it so the
			// consumer does NOT advance the offset and retries on the next poll.
			log.Printf("[consumer p%d] SignalWorkflow failed workflow=%s — will retry: %v", partition, workflowID, err)
			return err
		}
		return nil
	}

	done := queue.StartKafkaConsumer(ctx, rdb, appDB, partition, processor)
	log.Printf("[consumer p%d] inbound Kafka consumer started", partition)
	<-done
	log.Printf("[consumer p%d] stopped", partition)
}

// ── Outbound Kafka consumer ───────────────────────────────────────────────────
// Reads from syncal-outbound-events partition p and starts an OutboundSyncWorkflow
// in Cadence per job. Offset is persisted to Postgres for durable resume.
func runOutboundConsumer(ctx context.Context, cfg *config.Config, appDB *db.DB, cadenceClient cadenceclient.Client, partition int) {
	brokerAddr := os.Getenv("KAFKA_BROKER")
	if brokerAddr == "" {
		brokerAddr = "localhost:9092"
	}

	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:   []string{brokerAddr},
		Topic:     queue.OutboundEventsTopic,
		Partition: partition,
		MinBytes:  1e3,
		MaxBytes:  10e6,
		MaxWait:   500 * time.Millisecond,
	})
	defer reader.Close()

	const workerID = "outbound-consumer"
	startOffset := outboundLoadOffset(ctx, appDB, workerID, partition)
	if err := reader.SetOffset(startOffset); err != nil {
		log.Printf("[outbound p%d] set offset error: %v", partition, err)
		return
	}
	log.Printf("[outbound p%d] started topic=%s start_offset=%d", partition, queue.OutboundEventsTopic, startOffset)

	for {
		msg, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				log.Printf("[outbound p%d] stopping", partition)
				return
			}
			log.Printf("[outbound p%d] fetch error: %v", partition, err)
			continue
		}

		var job queue.OutboundEventMessage
		if err := json.Unmarshal(msg.Value, &job); err != nil {
			log.Printf("[outbound p%d] decode error offset=%d — skipping: %v", partition, msg.Offset, err)
			outboundSaveOffset(ctx, appDB, workerID, partition, msg.Offset)
			continue
		}

		if err := outboundStartWorkflow(ctx, cadenceClient, cfg.CadenceTaskList, job); err != nil {
			log.Printf("[outbound p%d] workflow start failed job=%s: %v", partition, job.JobID[:8], err)
			continue
		}
		outboundSaveOffset(ctx, appDB, workerID, partition, msg.Offset)
	}
}

func outboundLoadOffset(ctx context.Context, d *db.DB, workerID string, partition int) int64 {
	if d == nil {
		return kafka.FirstOffset
	}
	var committed int64
	err := d.QueryRowContext(ctx,
		`SELECT "offset" FROM worker_offsets WHERE worker_id = $1 AND partition = $2`,
		workerID, partition,
	).Scan(&committed)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return kafka.FirstOffset
	}
	return committed + 1
}

func outboundSaveOffset(ctx context.Context, d *db.DB, workerID string, partition int, offset int64) {
	if d == nil {
		return
	}
	_, _ = d.ExecContext(ctx, `
		INSERT INTO worker_offsets (worker_id, partition, "offset", updated_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (worker_id, partition) DO UPDATE
		  SET "offset" = EXCLUDED."offset", updated_at = NOW()
	`, workerID, partition, offset)
}

func outboundStartWorkflow(ctx context.Context, cadenceClient cadenceclient.Client, taskList string, job queue.OutboundEventMessage) error {
	workflowID := "outbound-" + job.JobID
	if cadenceClient == nil {
		log.Printf("[outbound] mock: would start %s op=%s", workflowID, job.Operation)
		return nil
	}
	_, err := cadenceClient.StartWorkflow(ctx, cadenceclient.StartWorkflowOptions{
		ID:                           workflowID,
		TaskList:                     taskList,
		ExecutionStartToCloseTimeout: 2 * time.Hour,
		WorkflowIDReusePolicy:        cadenceclient.WorkflowIDReusePolicyAllowDuplicateFailedOnly,
	}, workflows.OutboundSyncWorkflow, job)
	if err != nil {
		if cadence.IsWorkflowExecutionAlreadyStartedError(err) {
			return nil
		}
		return err
	}
	log.Printf("[outbound] started workflow %s op=%s", workflowID, job.Operation)
	return nil
}

// migrateWebhookSigningSecrets encrypts any tenant_webhooks rows that still have
// a plaintext signing_secret and a NULL encrypted_signing_secret.
// SEC-5 FIX: called once at startup; idempotent — rows already encrypted are skipped.
// Uses SELECT ... FOR UPDATE SKIP LOCKED so concurrent pods don't collide.
func migrateWebhookSigningSecrets(d *db.DB) {
	if d == nil {
		return
	}
	ctx := context.Background()
	rows, err := d.QueryContext(ctx,
		`SELECT id, signing_secret FROM tenant_webhooks
		 WHERE encrypted_signing_secret IS NULL AND signing_secret != ''
		 FOR UPDATE SKIP LOCKED`)
	if err != nil {
		log.Printf("[startup] migrateWebhookSigningSecrets: query failed: %v", err)
		return
	}
	defer rows.Close()

	migrated := 0
	for rows.Next() {
		var id, plaintext string
		if err := rows.Scan(&id, &plaintext); err != nil {
			continue
		}
		encrypted, err := auth.Encrypt([]byte(plaintext), auth.MasterKeySeed)
		if err != nil {
			log.Printf("[startup] migrateWebhookSigningSecrets: encrypt failed for id=%s: %v", id, err)
			continue
		}
		// Write encrypted column, zero out plaintext — WHERE guard ensures idempotency.
		_, err = d.ExecContext(ctx,
			`UPDATE tenant_webhooks
			 SET encrypted_signing_secret = $1, signing_secret = ''
			 WHERE id = $2 AND encrypted_signing_secret IS NULL`,
			encrypted, id)
		if err != nil {
			log.Printf("[startup] migrateWebhookSigningSecrets: update failed for id=%s: %v", id, err)
			continue
		}
		migrated++
	}
	if migrated > 0 {
		log.Printf("[startup] migrateWebhookSigningSecrets: encrypted %d plaintext signing secret(s)", migrated)
	}
}
