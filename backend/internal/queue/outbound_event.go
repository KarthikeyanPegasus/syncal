package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	kafka "github.com/segmentio/kafka-go"
)

const OutboundEventsTopic = "syncal-outbound-events"

// OutboundEventOperation is the type of write operation being queued.
type OutboundEventOperation string

const (
	OpCreate OutboundEventOperation = "create"
	OpUpdate OutboundEventOperation = "update"
	OpDelete OutboundEventOperation = "delete"
)

// OutboundEventPayload carries the provider-agnostic event fields for create/update.
type OutboundEventPayload struct {
	Title          string             `json:"title"`
	Description    string             `json:"description,omitempty"`
	Location       string             `json:"location,omitempty"`
	StartTime      time.Time          `json:"start_time"`
	EndTime        time.Time          `json:"end_time"`
	Timezone       string             `json:"timezone,omitempty"`
	RecurrenceRule string             `json:"recurrence_rule,omitempty"`
	Transparency   string             `json:"transparency,omitempty"`
	Status         string             `json:"status,omitempty"`
	// TZ-1 FIX: all-day event fields
	IsAllDay      bool   `json:"is_all_day,omitempty"`
	DateOnlyStart string `json:"date_only_start,omitempty"`
	DateOnlyEnd   string `json:"date_only_end,omitempty"`
	// NTH-3/4/5 nice-to-have fields
	Visibility     string `json:"visibility,omitempty"`
	ConferenceURL  string `json:"conference_url,omitempty"`
	Color          string `json:"color,omitempty"`
	OrganizerEmail string `json:"organizer_email,omitempty"`
	Attendees      []OutboundAttendee `json:"attendees,omitempty"`
}

// OutboundAttendee is a single attendee in an OutboundEventPayload.
type OutboundAttendee struct {
	Email string `json:"email"`
	Name  string `json:"name,omitempty"`
}

// OutboundEventMessage is the Kafka message published when a tenant writes an event
// via the SynCal API.  The outbound worker drains this topic, enforcing per-tenant
// per-provider per-account rate limits before each upstream provider API call.
//
// Ordering guarantee
// ──────────────────
// OrderingKey (= "tenantID:provider:accountID:calendarID") is set as the Kafka message Key.
// The kafka.Hash balancer maps the same key deterministically to the same partition,
// so ALL operations for one calendar are totally ordered within that partition:
//
//   create → update → delete   (cannot be reordered across the wire)
//
// Granularity is per-calendar (not per-account) so that operations on different
// calendars within the same account can be processed concurrently. Events on
// different calendars are independent, so this carries no ordering risk.
//
// The worker must NOT skip a failed message and process the next one; it must
// retry in-place (blocking the partition head) so the ordering guarantee is never
// violated. Re-enqueueing would append the message to the end of the partition,
// which breaks ordering. See processJobWithRetry in the worker for the correct
// backoff-and-block pattern.
type OutboundEventMessage struct {
	// Ordering key — equals the Kafka message Key; stored in the payload so
	// it is visible in DLQ rows, log lines, and replay tooling without having
	// to re-derive it from the routing fields.
	OrderingKey string `json:"ordering_key"` // tenantID:provider:accountID:calendarID

	// Routing / identity
	JobID              string                 `json:"job_id"`               // uuid for idempotency + tracing
	Operation          OutboundEventOperation `json:"operation"`            // create | update | delete
	TenantID           string                 `json:"tenant_id"`
	CalendarID         string                 `json:"calendar_id"`          // SynCal calendar UUID
	ProviderCalendarID string                 `json:"provider_calendar_id"` // provider's native calendar ID
	AccountID          string                 `json:"account_id"`           // SynCal account UUID
	Provider           string                 `json:"provider"`             // google | outlook | caldav
	UserID             string                 `json:"user_id"`              // tenant's user identifier (also Graph mailbox for Outlook)
	EntityID           string                 `json:"entity_id,omitempty"`  // provider-assigned event entity identifier (Google event id, Outlook event id)

	// For update / delete only
	EventID         string `json:"event_id,omitempty"`          // SynCal events.id
	ProviderEventID string `json:"provider_event_id,omitempty"` // provider's native event ID

	// Event data (nil for delete)
	Payload *OutboundEventPayload `json:"payload,omitempty"`

	// Retry bookkeeping (in-place only — never re-enqueue; see ordering note above)
	RetryCount  int       `json:"retry_count"`
	EnqueuedAt  time.Time `json:"enqueued_at"`
	LastErrorAt time.Time `json:"last_error_at,omitempty"`
	LastError   string    `json:"last_error,omitempty"`
}

// OrderingKeyFor builds the canonical ordering / Kafka partition key.
// Format: "tenantID:provider:accountID:calendarID:discriminator"
//
// The discriminator controls the granularity of sequential ordering:
//   - Create operations use the JobID (globally unique) so each create gets its
//     own goroutine in the worker and all creates run in parallel.
//   - Update / Delete operations use the SynCal EventID so that all mutations
//     on the same event are totally ordered (Create must complete before Update,
//     Update before Delete). If an Update arrives while the Create is still
//     in-flight the worker's retry logic handles the transient "no provider_event_id"
//     error within the exponential-backoff window.
func OrderingKeyFor(tenantID, provider, accountID, calendarID, discriminator string) string {
	return fmt.Sprintf("%s:%s:%s:%s:%s", tenantID, provider, accountID, calendarID, discriminator)
}

// sharedWriter is a package-level shared kafka.Writer reused across all calls.
// SCALE-6 FIX: avoids opening a new TCP connection per PublishOutboundEvent call.
var (
	sharedWriterOnce   sync.Once
	sharedWriter       *kafka.Writer
)

func getSharedWriter() *kafka.Writer {
	sharedWriterOnce.Do(func() {
		sharedWriter = &kafka.Writer{
			Addr:         kafka.TCP(getKafkaBrokers()...),
			Topic:        OutboundEventsTopic,
			Balancer:     &kafka.Hash{},
			BatchSize:    100,
			BatchTimeout: 10 * time.Millisecond,
		}
	})
	return sharedWriter
}

// PublishOutboundEvent stamps OrderingKey on the message, writes it to the Kafka
// topic with that key (consistent hash → same partition every time), and increments
// the per-calendar outbound queue depth counter in Redis.
func PublishOutboundEvent(ctx context.Context, rdb *redis.Client, msg OutboundEventMessage) error {
	// Derive ordering key at the correct granularity (see OrderingKeyFor).
	discriminator := msg.EventID // update / delete: ordered per-event
	if msg.Operation == OpCreate {
		discriminator = msg.JobID // create: fully parallel (each job is independent)
	}
	msg.OrderingKey = OrderingKeyFor(msg.TenantID, msg.Provider, msg.AccountID, msg.CalendarID, discriminator)

	writer := getSharedWriter()

	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("outbound: marshal message: %w", err)
	}

	kmsg := kafka.Message{
		Key:   []byte(msg.OrderingKey), // Kafka routes by this key; payload mirrors it
		Value: payload,
	}

	if err := writer.WriteMessages(ctx, kmsg); err != nil {
		log.Printf("outbound: failed to publish job %s (key=%s): %v", msg.JobID, msg.OrderingKey, err)
		return fmt.Errorf("outbound: kafka write: %w", err)
	}

	// Track per-calendar outbound queue depth (reuses the existing Redis counter pattern)
	IncrQueueDepth(ctx, rdb, msg.TenantID, msg.Provider, msg.UserID, msg.CalendarID)

	log.Printf("outbound: queued %s job %s key=%s calendar=%s",
		msg.Operation, msg.JobID[:8], msg.OrderingKey, msg.CalendarID[:8])
	return nil
}
