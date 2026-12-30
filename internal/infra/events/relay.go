package events

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/errgroup"
)

const (
	maximumRelayBatchSize = 100
	publishBatchTimeout   = time.Minute
	leaseQueryTimeout     = 5 * time.Second
	defaultPollInterval   = 5 * time.Second
	defaultPublishLease   = 30 * time.Second
	streamMaximumLength   = 50_000
	maximumPublishError   = 1000
	listenerRetryInitial  = 250 * time.Millisecond
	listenerRetryMaximum  = 5 * time.Second
	listenerConnectLimit  = 5 * time.Second
	listenerCloseLimit    = time.Second
)

type Relay struct {
	pool         *pgxpool.Pool
	redis        *redis.Client
	logger       *slog.Logger
	pollInterval time.Duration
	publishLease time.Duration
	batchSize    int
}

func NewRelay(
	pool *pgxpool.Pool,
	redisClient *redis.Client,
	concurrency int,
	logger *slog.Logger,
) (*Relay, error) {
	if concurrency < 1 {
		return nil, fmt.Errorf("outbox publication concurrency must be positive")
	}
	return &Relay{
		pool: pool, redis: redisClient, logger: logger,
		pollInterval: defaultPollInterval, publishLease: defaultPublishLease,
		batchSize: min(maximumRelayBatchSize, concurrency),
	}, nil
}

func (relay *Relay) Run(ctx context.Context) error {
	wake := make(chan struct{}, 1)
	listenerDone := make(chan struct{})
	go func() {
		defer close(listenerDone)
		relay.listen(ctx, wake)
	}()
	defer func() { <-listenerDone }()

	ticker := time.NewTicker(relay.pollInterval)
	defer ticker.Stop()
	relay.drain(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-wake:
			relay.drain(ctx)
		case <-ticker.C:
			relay.drain(ctx)
		}
	}
}

func (relay *Relay) listen(ctx context.Context, wake chan<- struct{}) {
	delay := listenerRetryInitial
	for ctx.Err() == nil {
		subscribedAt, err := relay.listenConnection(ctx, wake, delay != listenerRetryInitial)
		if ctx.Err() != nil {
			return
		}
		// Keep backing off if a connection succeeds but drops again immediately.
		if !subscribedAt.IsZero() && time.Since(subscribedAt) >= listenerRetryMaximum {
			delay = listenerRetryInitial
		}
		level := slog.LevelDebug
		if delay == listenerRetryInitial {
			level = slog.LevelWarn
		}
		relay.logger.Log(ctx, level, "Outbox notification listener unavailable. Polling remains active.",
			"event", "outbox.listener.failed", "operation", "outbox.listen",
			"retry_after_ms", delay.Milliseconds(), "error", err)

		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, listenerRetryMaximum)
	}
}

func (relay *Relay) listenConnection(ctx context.Context, wake chan<- struct{}, recovering bool) (time.Time, error) {
	setup, cancel := context.WithTimeout(ctx, listenerConnectLimit)
	connection, err := relay.pool.Acquire(setup)
	if err != nil {
		cancel()
		return time.Time{}, fmt.Errorf("acquire outbox listener connection: %w", err)
	}
	// Discard the dedicated session so a live subscription cannot return to the pool.
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), listenerCloseLimit)
		defer stop()
		_ = connection.Conn().Close(cleanup)
		connection.Release()
	}()
	_, err = connection.Exec(setup, "LISTEN outbox_events")
	cancel()
	if err != nil {
		return time.Time{}, fmt.Errorf("listen for outbox events: %w", err)
	}
	subscribedAt := time.Now()
	if recovering {
		relay.logger.InfoContext(ctx, "Outbox notification listener recovered",
			"event", "outbox.listener.recovered", "operation", "outbox.listen")
	}
	// Subscribe before waking the durable scan so commits during the gap are recovered.
	for {
		select {
		case wake <- struct{}{}:
		default:
		}
		if _, err := connection.Conn().WaitForNotification(ctx); err != nil {
			return subscribedAt, fmt.Errorf("wait for outbox notification: %w", err)
		}
	}
}

func (relay *Relay) drain(ctx context.Context) {
	for {
		published, err := relay.publishBatch(ctx)
		if err != nil {
			relay.logger.ErrorContext(ctx, "Could not publish outbox events",
				"event", "outbox.publish.failed", "operation", "outbox.publish", "error", err)
			return
		}
		if published < relay.batchSize {
			return
		}
	}
}

func (relay *Relay) publishBatch(ctx context.Context) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, publishBatchTimeout)
	defer cancel()
	claimID := uuid.New()
	claimCtx, stop := context.WithTimeout(ctx, leaseQueryTimeout)
	events, err := relay.claimBatch(claimCtx, claimID)
	stop()
	if err != nil || len(events) == 0 {
		return 0, err
	}

	// One claim covers at most one wave of publications. A single heartbeat
	// renews that wave and cancels Redis work if ownership is uncertain.
	ids := make([]uuid.UUID, len(events))
	failures := make([]string, len(events))
	for index, event := range events {
		ids[index] = event.ID
	}
	group, publishCtx := errgroup.WithContext(ctx)
	done := make(chan struct{})
	group.Go(func() error { return relay.heartbeat(publishCtx, done, claimID, ids) })
	group.Go(func() error {
		defer close(done)
		var publications sync.WaitGroup
		for index, event := range events {
			publications.Go(func() {
				if err := relay.publishEvent(publishCtx, event); err != nil {
					message := err.Error()
					failures[index] = message[:min(len(message), maximumPublishError)]
				}
			})
		}
		publications.Wait()
		return nil
	})
	if err := group.Wait(); err != nil {
		return 0, err
	}

	// Stop renewing before releasing any claims. Check both ownership and
	// age at the write, including when a paused process resumes before takeover.
	checkpoint, cancelCheckpoint := context.WithTimeout(ctx, leaseQueryTimeout)
	defer cancelCheckpoint()
	tag, err := relay.pool.Exec(checkpoint, `UPDATE outbox_events AS e SET
		published_at = CASE WHEN result.failure = '' THEN clock_timestamp() END,
		publish_attempts = publish_attempts + 1,
		last_publish_error = NULLIF(result.failure, ''),
		publish_claim_id = NULL, publish_claimed_at = NULL
		FROM unnest($1::uuid[], $2::text[]) AS result(id, failure)
		WHERE e.id = result.id AND publish_claim_id = $3 AND published_at IS NULL
			AND publish_claimed_at > clock_timestamp() - $4::interval`,
		ids, failures, claimID, relay.publishLease.String())
	if err != nil {
		return 0, fmt.Errorf("checkpoint outbox publications: %w", err)
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return 0, fmt.Errorf("outbox claim %s lost before checkpoint", claimID)
	}
	published := 0
	for _, failure := range failures {
		if failure == "" {
			published++
		}
	}
	return published, nil
}

func (relay *Relay) heartbeat(ctx context.Context, done <-chan struct{}, claimID uuid.UUID, ids []uuid.UUID) error {
	ticker := time.NewTicker(relay.publishLease / 3)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return nil
		case <-ticker.C:
			queryCtx, cancel := context.WithTimeout(ctx, leaseQueryTimeout)
			tag, err := relay.pool.Exec(queryCtx, `UPDATE outbox_events SET publish_claimed_at = clock_timestamp()
				WHERE id = ANY($1::uuid[]) AND publish_claim_id = $2 AND published_at IS NULL
				AND publish_claimed_at > clock_timestamp() - $3::interval`, ids, claimID, relay.publishLease.String())
			cancel()
			if err != nil {
				return fmt.Errorf("renew outbox claim: %w", err)
			}
			if tag.RowsAffected() != int64(len(ids)) {
				return fmt.Errorf("outbox claim %s lost during publication", claimID)
			}
		}
	}
}

func (relay *Relay) publishEvent(ctx context.Context, event Event) error {
	messageContext := otel.GetTextMapPropagator().Extract(ctx, event.TraceContext)
	messageContext, span := otel.Tracer("github.com/Rahmannugar/consumel-server/internal/infra/events").Start(
		messageContext, "outbox.publish", trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(attribute.String("messaging.message.id", event.ID.String())),
	)
	defer span.End()
	started := time.Now()
	relay.logger.InfoContext(messageContext, "Outbox publication started",
		"event", "outbox.publish.started", "operation", "outbox.publish",
		"event_id", event.ID, "event_type", event.Type,
		"aggregate_type", event.AggregateType, "aggregate_id", event.AggregateID)
	publishErr := relay.publish(messageContext, event)
	if publishErr != nil {
		relay.logger.WarnContext(messageContext, "Outbox publication will retry",
			"event", "outbox.publish.retry", "operation", "outbox.publish",
			"event_id", event.ID, "event_type", event.Type,
			"aggregate_type", event.AggregateType, "aggregate_id", event.AggregateID,
			"duration_ms", time.Since(started).Milliseconds(), "error", publishErr)
		span.RecordError(publishErr)
		return publishErr
	}
	relay.logger.InfoContext(messageContext, "Outbox publication completed",
		"event", "outbox.publish.completed", "operation", "outbox.publish",
		"event_id", event.ID, "event_type", event.Type,
		"aggregate_type", event.AggregateType, "aggregate_id", event.AggregateID,
		"duration_ms", time.Since(started).Milliseconds())
	return nil
}

func (relay *Relay) claimBatch(ctx context.Context, claimID uuid.UUID) ([]Event, error) {
	// SKIP LOCKED coordinates relay instances only for this short claim. The
	// lease, rather than a database lock, owns the rows during Redis I/O.
	rows, err := relay.pool.Query(ctx, `WITH candidates AS (
		SELECT id FROM outbox_events
		WHERE published_at IS NULL AND available_at <= now()
			AND (publish_claimed_at IS NULL OR publish_claimed_at <= now() - $3::interval)
		ORDER BY available_at, id
		FOR UPDATE SKIP LOCKED
		LIMIT $2
	)
	UPDATE outbox_events AS event
	SET publish_claim_id = $1, publish_claimed_at = clock_timestamp()
	FROM candidates
	WHERE event.id = candidates.id
	RETURNING event.id, event.event_type, event.aggregate_type, event.aggregate_id,
		event.payload, event.trace_context, event.occurred_at`,
		claimID, relay.batchSize, relay.publishLease.String())
	if err != nil {
		return nil, fmt.Errorf("claim outbox events: %w", err)
	}
	defer rows.Close()
	events := make([]Event, 0, relay.batchSize)
	for rows.Next() {
		var event Event
		if err := rows.Scan(
			&event.ID, &event.Type, &event.AggregateType, &event.AggregateID,
			&event.Payload, &event.TraceContext, &event.OccurredAt,
		); err != nil {
			return nil, fmt.Errorf("scan claimed outbox event: %w", err)
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate claimed outbox events: %w", err)
	}
	return events, nil
}

// Redis 8.2 has no native producer idempotency. Check and append atomically
// across a lost XADD response or PostgreSQL checkpoint. A receipt is useful
// only while the matching stream entry exists. Missing evidence means replay,
// so consumers still use durable business IDs for idempotency.
var publishOnce = redis.NewScript(`
local cursor = redis.call('GET', KEYS[2])
if cursor then
	local entries = redis.call('XRANGE', KEYS[1], cursor, cursor)
	if #entries == 1 and entries[1][2][1] == 'event_id' and entries[1][2][2] == ARGV[2] then
		return cursor
	end
end
local id = redis.call('XADD', KEYS[1], 'ACKED', 'MAXLEN', '~', ARGV[1], '*',
	'event_id', ARGV[2], 'event_type', ARGV[3], 'aggregate_type', ARGV[4],
	'aggregate_id', ARGV[5], 'payload', ARGV[6], 'occurred_at', ARGV[7], 'trace_context', ARGV[8])
redis.call('SET', KEYS[2], id, 'EX', ARGV[9])
return id
`)

func (relay *Relay) publish(ctx context.Context, event Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !json.Valid(event.Payload) {
		return fmt.Errorf("event %s has invalid JSON payload", event.ID)
	}
	// Keep receipts for several recovery windows, not the business retention period.
	keys := []string{StreamName, StreamName + ":receipt:" + event.ID.String()}
	err := publishOnce.Run(ctx, relay.redis, keys, streamMaximumLength,
		event.ID.String(), event.Type, event.AggregateType, event.AggregateID.String(),
		string(event.Payload), event.OccurredAt.UTC().Format(time.RFC3339Nano),
		encodeTraceContext(event.TraceContext), int64(4*relay.publishLease/time.Second)).Err()
	if err != nil {
		return fmt.Errorf("publish event %s to Redis Streams: %w", event.ID, err)
	}
	return nil
}

func ParseStreamEvent(message redis.XMessage) (Event, error) {
	value := func(name string) (string, error) {
		raw, ok := message.Values[name]
		if !ok {
			return "", fmt.Errorf("stream message %s is missing %s", message.ID, name)
		}
		text, ok := raw.(string)
		if !ok {
			return "", fmt.Errorf("stream message %s has invalid %s", message.ID, name)
		}
		return text, nil
	}
	idText, err := value("event_id")
	if err != nil {
		return Event{}, err
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		return Event{}, fmt.Errorf("parse event ID: %w", err)
	}
	aggregateIDText, err := value("aggregate_id")
	if err != nil {
		return Event{}, err
	}
	aggregateID, err := uuid.Parse(aggregateIDText)
	if err != nil {
		return Event{}, fmt.Errorf("parse aggregate ID: %w", err)
	}
	eventType, err := value("event_type")
	if err != nil {
		return Event{}, err
	}
	aggregateType, err := value("aggregate_type")
	if err != nil {
		return Event{}, err
	}
	payloadText, err := value("payload")
	if err != nil {
		return Event{}, err
	}
	payload := json.RawMessage(payloadText)
	if !json.Valid(payload) {
		return Event{}, fmt.Errorf("stream message %s has invalid JSON payload", message.ID)
	}
	occurredText, err := value("occurred_at")
	if err != nil {
		return Event{}, err
	}
	occurredAt, err := time.Parse(time.RFC3339Nano, occurredText)
	if err != nil {
		return Event{}, fmt.Errorf("parse event occurrence time: %w", err)
	}
	traceContext := propagation.MapCarrier{}
	if encoded, ok := message.Values["trace_context"].(string); ok && encoded != "" {
		if err := json.Unmarshal([]byte(encoded), &traceContext); err != nil {
			return Event{}, fmt.Errorf("decode stream trace context: %w", err)
		}
	}
	return Event{
		ID: id, Type: eventType, AggregateType: aggregateType,
		AggregateID: aggregateID, Payload: payload, TraceContext: traceContext, OccurredAt: occurredAt,
	}, nil
}

func encodeTraceContext(carrier propagation.MapCarrier) string {
	encoded, err := json.Marshal(carrier)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}
