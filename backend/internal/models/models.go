package models

import (
	"time"
)

// Tenant represents a B2B client organization.
type Tenant struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	CompanyURL string    `json:"company_url,omitempty"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// TenantAPIKey represents a tenant's API key for authentication.
type TenantAPIKey struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"tenant_id"`
	KeyPrefix  string     `json:"key_prefix"`
	HashedKey  string     `json:"-"` // Never expose in JSON
	Name       string     `json:"name"`
	Scopes     []string   `json:"scopes"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// TenantOAuthConfig stores custom OAuth credentials per tenant per provider.
type TenantOAuthConfig struct {
	ID                    string    `json:"id"`
	TenantID              string    `json:"tenant_id"`
	Provider              string    `json:"provider"`
	ClientID              string    `json:"client_id"`
	EncryptedClientSecret []byte    `json:"-"`
	KMSKeyVersion         string    `json:"kms_key_version"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

// Account represents a connected calendar account (end-user).
type Account struct {
	ID                   string    `json:"id"`
	TenantID             *string   `json:"tenant_id,omitempty"`
	EntityID             string    `json:"entity_id"` // tenant-defined identifier (was user_id)
	Provider             string    `json:"provider"`
	Email                string    `json:"email"`
	Status               string    `json:"status"`
	EncryptedCredentials []byte    `json:"-"`
	KMSKeyVersion        string    `json:"kms_key_version"`
	TokenExpiresAt       *time.Time `json:"token_expires_at,omitempty"`
	CreatedAt            time.Time `json:"created_at"`
	UpdatedAt            time.Time `json:"updated_at"`
}

// Calendar represents a single calendar from any provider.
type Calendar struct {
	ID                 string     `json:"id"`
	AccountID          string     `json:"account_id"`
	ProviderCalendarID string     `json:"provider_calendar_id"`
	Name               string     `json:"name"`
	Description        *string    `json:"description,omitempty"`
	Timezone           string     `json:"timezone"`
	IsPrimary          bool       `json:"is_primary"`
	IsReadOnly         bool       `json:"is_read_only"`
	SyncToken          *string    `json:"sync_token,omitempty"`
	WebhookChannelID   *string    `json:"webhook_channel_id,omitempty"`
	WebhookResourceID  *string    `json:"webhook_resource_id,omitempty"`
	WebhookExpiresAt   *time.Time `json:"webhook_expires_at,omitempty"`
	LastSyncedAt       *time.Time `json:"last_synced_at,omitempty"`

	// Cache-layer sync tracking (migration 000013)
	ConflictCount int  `json:"conflict_count"`
	Bootstrapped  bool `json:"bootstrapped"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Event represents a unified calendar event.
type Event struct {
	ID               string    `json:"id"`
	CalendarID       string    `json:"calendar_id"`
	TenantID         *string   `json:"tenant_id,omitempty"` // NTH-11: denormalized for future sharding
	ProviderEventID  string    `json:"provider_event_id"`
	Title            *string   `json:"title,omitempty"`
	Description      *string   `json:"description,omitempty"`
	Location         *string   `json:"location,omitempty"`
	StartTime        time.Time `json:"start_time"`
	EndTime          time.Time `json:"end_time"`
	Timezone         string    `json:"timezone"`
	Status           string    `json:"status"`
	Transparency     string    `json:"transparency"`
	RecurrenceRule   *string   `json:"recurrence_rule,omitempty"`
	RecurringEventID *string   `json:"recurring_event_id,omitempty"`

	// TZ-1 FIX: all-day event fields
	IsAllDay      bool    `json:"is_all_day"`
	DateOnlyStart *string `json:"date_only_start,omitempty"` // "2006-01-02" when is_all_day=true
	DateOnlyEnd   *string `json:"date_only_end,omitempty"`   // "2006-01-02" when is_all_day=true

	// SYNC-1 FIX: EXDATE/RDATE storage
	Exdate       *string `json:"exdate,omitempty"`       // newline-separated EXDATE/RDATE lines
	RecurrenceID *string `json:"recurrence_id,omitempty"` // RECURRENCE-ID override date

	// GOOGLE-2 FIX: organizer
	OrganizerEmail *string `json:"organizer_email,omitempty"`

	// NTH-3/NTH-4/NTH-5 nice-to-have fields
	ConferenceURL *string `json:"conference_url,omitempty"`
	Color         *string `json:"color,omitempty"`
	Visibility    string  `json:"visibility"` // default|public|private|confidential

	ETag      *string `json:"etag,omitempty"`
	VersionID int     `json:"version_id"`

	// Cache-layer sync tracking (migration 000013)
	CanonicalHash    *string `json:"canonical_hash,omitempty"`
	LastInboundHash  *string `json:"last_inbound_hash,omitempty"`
	LastOutboundHash *string `json:"last_outbound_hash,omitempty"`
	SyncState        string  `json:"sync_state"`

	// Timestamps for last_write_wins resolution (migration 000015)
	LastInboundAt  *time.Time `json:"last_inbound_at,omitempty"`
	LastOutboundAt *time.Time `json:"last_outbound_at,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Attendee represents an event attendee.
type Attendee struct {
	ID             string    `json:"id"`
	EventID        string    `json:"event_id"`
	Email          string    `json:"email"`
	Name           *string   `json:"name,omitempty"`
	ResponseStatus string    `json:"response_status"`
	IsOrganizer    bool      `json:"is_organizer"`
	CreatedAt      time.Time `json:"created_at"`
}

// SyncLog represents a synchronization log entry.
type SyncLog struct {
	ID            string    `json:"id"`
	CalendarID    string    `json:"calendar_id"`
	SyncType      string    `json:"sync_type"`
	Status        string    `json:"status"`
	DurationMs    int       `json:"duration_ms"`
	EventsSynced  int       `json:"events_synced"`
	ErrorMessage  *string   `json:"error_message,omitempty"`
	TriggerReason *string   `json:"trigger_reason,omitempty"` // SCALE-2 FIX: audit trail
	CreatedAt     time.Time `json:"created_at"`
}

// OAuthState represents the encrypted state parameter in OAuth flows.
// SEC-4 FIX: CreatedAt is included so stale states can be rejected.
type OAuthState struct {
	TenantID    string    `json:"tenant_id"`
	EntityID    string    `json:"entity_id"`
	RedirectURI string    `json:"redirect_uri"`
	Provider    string    `json:"provider"`
	Nonce       string    `json:"nonce"`
	CreatedAt   time.Time `json:"created_at"` // SEC-4: replay attack prevention
}

// SyncType constants
const (
	SyncTypeWebhook         = "webhook"
	SyncTypeFullSync        = "full_sync"
	SyncTypePollingFallback = "polling_fallback"
	SyncTypeSafety          = "safety_polling"
	SyncTypeOutbound        = "outbound"
)

// SyncStatus constants
const (
	SyncStatusSuccess = "success"
	SyncStatusFailed  = "failed"
)

// TriggerReason constants
const (
	TriggerReasonTokenExpired = "token_expired"
	TriggerReasonManual       = "manual"
	TriggerReasonWebhook      = "webhook"
	TriggerReasonSafetyPoll   = "safety_poll"
)

// EventStatus constants
const (
	EventStatusConfirmed = "confirmed"
	EventStatusTentative = "tentative"
	EventStatusCancelled = "cancelled"
)

// Transparency constants
const (
	TransparencyOpaque      = "opaque"
	TransparencyTransparent = "transparent"
)

// Visibility constants
const (
	VisibilityDefault      = "default"
	VisibilityPublic       = "public"
	VisibilityPrivate      = "private"
	VisibilityConfidential = "confidential"
)

// Provider constants
const (
	ProviderGoogle  = "google"
	ProviderOutlook = "outlook"
	ProviderCalDAV  = "caldav"
	ProviderICal    = "ical"
)

// AccountStatus constants
const (
	AccountStatusActive          = "active"
	AccountStatusInvalidCreds    = "invalid_credentials"
	AccountStatusSuspended       = "suspended"
	AccountStatusRequiresReauth  = "requires_reauth"
)

// SyncState constants — event-level sync state machine (migration 000013).
const (
	SyncStateSynced          = "synced"
	SyncStatePendingOutbound = "pending_outbound"
	SyncStatePendingInbound  = "pending_inbound"
	SyncStateConflict        = "conflict"
)

// SyncDirection constants — calendar-level direction setting.
const (
	SyncDirectionBoth     = "both"
	SyncDirectionInbound  = "inbound"
	SyncDirectionOutbound = "outbound"
)
