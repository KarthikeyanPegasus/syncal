package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
	kafka "github.com/segmentio/kafka-go"

	"github.com/spidey/syncal/internal/db"
)

const WebhookTopic = "webhook-notifications"

type WebhookNotification struct {
	CalendarID string    `json:"calendar_id"`
	Provider   string    `json:"provider"`
	TenantID   string    `json:"tenant_id"`
	Email      string    `json:"email"`
	UserID     string    `json:"user_id"`
	EnqueuedAt time.Time `json:"enqueued_at"`
}

// queueDepthKey builds the Redis key for outbound per-calendar Kafka queue depth.
func queueDepthKey(tenantID, provider, email, calendarID string) string {
	return fmt.Sprintf("queue_depth:%s:%s:%s:%s", tenantID, provider, email, calendarID)
}

// inboundDepthKey builds the Redis key for inbound (webhook) queue depth.
// Separate from the outbound counter so the two can be read independently.
func inboundDepthKey(tenantID, provider, email, calendarID string) string {
	return fmt.Sprintf("ib_depth:%s:%s:%s:%s", tenantID, provider, email, calendarID)
}

// IncrInboundQueueDepth atomically increments the per-calendar inbound webhook depth.
func IncrInboundQueueDepth(ctx context.Context, rdb *redis.Client, tenantID, provider, email, calendarID string) {
	if rdb == nil || tenantID == "" || email == "" || calendarID == "" {
		return
	}
	rdb.Incr(ctx, inboundDepthKey(tenantID, provider, email, calendarID))
}

// DecrInboundQueueDepth atomically decrements the inbound depth, flooring at 0.
func DecrInboundQueueDepth(ctx context.Context, rdb *redis.Client, tenantID, provider, email, calendarID string) {
	if rdb == nil || tenantID == "" || email == "" || calendarID == "" {
		return
	}
	decrFloorZeroScript.Run(ctx, rdb, []string{inboundDepthKey(tenantID, provider, email, calendarID)})
}

// GetInboundQueueDepth returns the current inbound webhook depth for a calendar, or 0 on error.
func GetInboundQueueDepth(ctx context.Context, rdb *redis.Client, tenantID, provider, email, calendarID string) int64 {
	if rdb == nil || tenantID == "" || email == "" || calendarID == "" {
		return 0
	}
	val, err := rdb.Get(ctx, inboundDepthKey(tenantID, provider, email, calendarID)).Int64()
	if err != nil || val < 0 {
		return 0
	}
	return val
}

// IncrQueueDepth atomically increments the per-calendar Kafka queue depth counter.
func IncrQueueDepth(ctx context.Context, rdb *redis.Client, tenantID, provider, email, calendarID string) {
	if rdb == nil || tenantID == "" || email == "" || calendarID == "" {
		return
	}
	rdb.Incr(ctx, queueDepthKey(tenantID, provider, email, calendarID))
}

// decrFloorZeroScript decrements the counter but floors it at 0.
// This prevents the counter from going negative when Redis is restarted
// (counter reset to 0) while Kafka still has unconsumed messages.
var decrFloorZeroScript = redis.NewScript(`
	local v = redis.call("get", KEYS[1])
	if not v or tonumber(v) <= 0 then
		redis.call("set", KEYS[1], 0)
		return 0
	end
	return redis.call("decr", KEYS[1])
`)

// DecrQueueDepth atomically decrements the per-calendar Kafka queue depth counter,
// flooring at 0 to prevent negative drift when Redis is restarted mid-flight.
func DecrQueueDepth(ctx context.Context, rdb *redis.Client, tenantID, provider, email, calendarID string) {
	if rdb == nil || tenantID == "" || email == "" || calendarID == "" {
		return
	}
	decrFloorZeroScript.Run(ctx, rdb, []string{queueDepthKey(tenantID, provider, email, calendarID)})
}

// GetQueueDepth returns the current per-calendar Kafka queue depth, or 0 on error.
// The value is clamped to ≥0 as a safety net against any counter skew.
func GetQueueDepth(ctx context.Context, rdb *redis.Client, tenantID, provider, email, calendarID string) int64 {
	if rdb == nil || tenantID == "" || email == "" || calendarID == "" {
		return 0
	}
	val, err := rdb.Get(ctx, queueDepthKey(tenantID, provider, email, calendarID)).Int64()
	if err != nil || val < 0 {
		return 0
	}
	return val
}

func getKafkaBrokers() []string {
	broker := os.Getenv("KAFKA_BROKER")
	if broker == "" {
		broker = "localhost:9092"
	}
	return []string{broker}
}

// ── Topic provisioning ──────────────────────────────────────────────────────

// EnsureTopicPartitions creates the topic with the desired partition count if it
// does not exist, or expands it when the current count is lower.
//
// Call this once on consumer startup before reading any partition.  The function
// is idempotent: calling it on an already-correct topic is a no-op.
func EnsureTopicPartitions(ctx context.Context, topic string, desired int) error {
	brokers := getKafkaBrokers()

	conn, err := kafka.DialContext(ctx, "tcp", brokers[0])
	if err != nil {
		return fmt.Errorf("kafka dial: %w", err)
	}
	defer conn.Close()

	// Resolve the cluster controller — admin operations must go there.
	controller, err := conn.Controller()
	if err != nil {
		return fmt.Errorf("kafka controller: %w", err)
	}
	ctrlConn, err := kafka.DialContext(ctx, "tcp", fmt.Sprintf("%s:%d", controller.Host, controller.Port))
	if err != nil {
		return fmt.Errorf("kafka controller dial: %w", err)
	}
	defer ctrlConn.Close()

	// Attempt to create the topic. Returns an error if it already exists; we
	// check partition count afterwards in both the success and the error path.
	createErr := ctrlConn.CreateTopics(kafka.TopicConfig{
		Topic:             topic,
		NumPartitions:     desired,
		ReplicationFactor: 1,
	})

	// Read current partition count regardless of whether Create succeeded.
	partitions, readErr := conn.ReadPartitions(topic)
	if readErr != nil {
		return fmt.Errorf("kafka read partitions for %q: %w", topic, readErr)
	}

	current := len(partitions)
	if current >= desired {
		if createErr == nil {
			log.Printf("kafka: created topic %q with %d partitions", topic, desired)
		} else {
			log.Printf("kafka: topic %q already has %d partition(s) (desired %d) — ok", topic, current, desired)
		}
		return nil
	}

	// Topic exists but has fewer partitions than desired — expand it via the
	// CreatePartitions admin API (directed at the cluster controller).
	log.Printf("kafka: topic %q has %d partition(s), expanding to %d", topic, current, desired)
	ctrlAddr := fmt.Sprintf("%s:%d", controller.Host, controller.Port)
	client := &kafka.Client{}
	resp, err := client.CreatePartitions(ctx, &kafka.CreatePartitionsRequest{
		Addr: kafka.TCP(ctrlAddr),
		Topics: []kafka.TopicPartitionsConfig{
			{Name: topic, Count: int32(desired)},
		},
	})
	if err != nil {
		return fmt.Errorf("kafka CreatePartitions for %q: %w", topic, err)
	}
	if topicErr := resp.Errors[topic]; topicErr != nil {
		return fmt.Errorf("kafka CreatePartitions %q: %w", topic, topicErr)
	}
	log.Printf("kafka: topic %q expanded to %d partitions", topic, desired)
	return nil
}

// ── Inbound webhook publisher ───────────────────────────────────────────────

// sharedInboundWriter is a package-level singleton reused across all inbound
// webhook publishes. Avoids opening a new TCP connection per push notification.
var (
	sharedInboundWriterOnce sync.Once
	sharedInboundWriter     *kafka.Writer
)

func getSharedInboundWriter() *kafka.Writer {
	sharedInboundWriterOnce.Do(func() {
		sharedInboundWriter = &kafka.Writer{
			Addr:  kafka.TCP(getKafkaBrokers()...),
			Topic: WebhookTopic,
			// Hash balancer: routes by message Key so all notifications for
			// the same calendar land on the same partition and are processed
			// by the same consumer pod (no concurrent inbound sync for one calendar).
			Balancer:     &kafka.Hash{},
			BatchSize:    50,
			BatchTimeout: 10 * time.Millisecond,
		}
	})
	return sharedInboundWriter
}

// PublishWebhookToKafka writes the webhook notification to the Kafka topic.
//
// Partition routing: the message Key is set to CalendarID so the kafka.Hash
// balancer maps every notification for a given calendar to the same partition.
// The consumer pod that owns that partition is therefore the sole processor for
// that calendar's notifications, preventing concurrent inbound syncs.
func PublishWebhookToKafka(ctx context.Context, rdb *redis.Client, notification WebhookNotification) error {
	if notification.EnqueuedAt.IsZero() {
		notification.EnqueuedAt = time.Now().UTC()
	}

	payload, err := json.Marshal(notification)
	if err != nil {
		return err
	}

	msg := kafka.Message{
		// Key drives hash-based partition assignment: same calendar → same partition.
		Key:   []byte(notification.CalendarID),
		Value: payload,
	}

	if err := getSharedInboundWriter().WriteMessages(ctx, msg); err != nil {
		log.Printf("Failed to publish to Kafka: %v (Is Kafka running?)", err)
		return err
	}

	IncrInboundQueueDepth(ctx, rdb, notification.TenantID, notification.Provider, notification.Email, notification.CalendarID)
	log.Printf("Produced webhook to Kafka topic %s for %s:%s:%s", WebhookTopic, notification.TenantID, notification.Provider, notification.Email)
	return nil
}

// ── Inbound consumer ────────────────────────────────────────────────────────

const inboundWorkerID = "inbound-consumer"

// loadInboundOffset returns the next Kafka offset to consume for a given partition.
//  1. Committed offset + 1 from Postgres worker_offsets (warm restart)
//  2. kafka.FirstOffset                                  (first-ever boot)
func loadInboundOffset(ctx context.Context, d *db.DB, partition int) int64 {
	if d == nil {
		log.Printf("inbound consumer p%d: no DB — starting from beginning", partition)
		return kafka.FirstOffset
	}
	var committed int64
	err := d.QueryRowContext(ctx,
		`SELECT "offset" FROM worker_offsets WHERE worker_id = $1 AND partition = $2`,
		inboundWorkerID, partition,
	).Scan(&committed)
	if err == sql.ErrNoRows {
		log.Printf("inbound consumer p%d: no committed offset — starting from beginning", partition)
		return kafka.FirstOffset
	}
	if err != nil {
		log.Printf("inbound consumer p%d: warn — could not read offset (%v) — starting from beginning", partition, err)
		return kafka.FirstOffset
	}
	log.Printf("inbound consumer p%d: resuming from DB offset %d", partition, committed+1)
	return committed + 1
}

// saveInboundOffset upserts the last successfully processed Kafka offset into Postgres.
func saveInboundOffset(ctx context.Context, d *db.DB, partition int, offset int64) {
	if d == nil {
		return
	}
	_, err := d.ExecContext(ctx, `
		INSERT INTO worker_offsets (worker_id, partition, "offset", updated_at)
		VALUES ($1, $2, $3, NOW())
		ON CONFLICT (worker_id, partition) DO UPDATE
		  SET "offset" = EXCLUDED."offset", updated_at = NOW()
	`, inboundWorkerID, partition, offset)
	if err != nil {
		log.Printf("inbound consumer p%d: warn — DB offset write failed (offset=%d): %v", partition, offset, err)
	}
}

// StartKafkaConsumer starts a blocking consumer loop on the given Kafka partition
// and returns a channel that is closed once the loop has exited.
//
// Offset strategy
// ───────────────
// Explicit partition assignment is used instead of a consumer group.  The
// committed offset is persisted in the worker_offsets Postgres table after each
// successfully processed message.  In a multi-pod (StatefulSet) deployment each
// pod reads exactly one partition: partition = pod ordinal.  This eliminates
// duplicate processing without relying on the Kafka group coordination protocol.
func StartKafkaConsumer(ctx context.Context, rdb *redis.Client, database *db.DB, partition int, processor func(ctx context.Context, notification WebhookNotification) error) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		startKafkaConsumerLoop(ctx, rdb, database, partition, processor)
	}()
	return done
}

func startKafkaConsumerLoop(ctx context.Context, rdb *redis.Client, database *db.DB, partition int, processor func(ctx context.Context, notification WebhookNotification) error) {
	reader := kafka.NewReader(kafka.ReaderConfig{
		Brokers:   getKafkaBrokers(),
		Topic:     WebhookTopic,
		Partition: partition,
		MinBytes:  1e3,
		MaxBytes:  10e6,
		MaxWait:   500 * time.Millisecond,
	})
	defer func() {
		if err := reader.Close(); err != nil {
			log.Printf("inbound consumer p%d: close error: %v", partition, err)
		}
		log.Printf("inbound consumer p%d: reader closed cleanly", partition)
	}()

	startOffset := loadInboundOffset(ctx, database, partition)
	if err := reader.SetOffset(startOffset); err != nil {
		log.Printf("inbound consumer p%d: failed to set offset %d: %v — continuing from current position", partition, startOffset, err)
	}

	log.Printf("inbound consumer: listening on topic=%s partition=%d start_offset=%d",
		WebhookTopic, partition, startOffset)

	for {
		msg, err := reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				log.Printf("inbound consumer p%d: shutting down", partition)
				return
			}
			log.Printf("inbound consumer p%d: fetch error: %v", partition, err)
			continue
		}

		var notif WebhookNotification
		if err := json.Unmarshal(msg.Value, &notif); err != nil {
			log.Printf("inbound consumer p%d: decode error offset=%d — skipping poison message: %v", partition, msg.Offset, err)
			saveInboundOffset(ctx, database, partition, msg.Offset)
			continue
		}

		if err := processor(ctx, notif); err != nil {
			log.Printf("inbound consumer p%d: processor error for %s:%s:%s: %v — not advancing offset",
				partition, notif.TenantID, notif.Provider, notif.Email, err)
			continue
		}

		DecrInboundQueueDepth(ctx, rdb, notif.TenantID, notif.Provider, notif.Email, notif.CalendarID)
		saveInboundOffset(ctx, database, partition, msg.Offset)
	}
}
