//go:build integration

package integration_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Rahmannugar/consumel-server/internal/infra/database/testdb"
	"github.com/Rahmannugar/consumel-server/internal/infra/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestOutboxRelayRecoversDroppedNotificationConnection(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	client := openRedis(t)
	logs := &pauseListenerRecovery{
		Handler: slog.NewTextHandler(io.Discard, nil),
		failed:  make(chan struct{}, 1),
		resume:  make(chan struct{}),
	}
	relay, err := events.NewRelay(pool, client, 2, slog.New(logs))
	if err != nil {
		t.Fatalf("create relay: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- relay.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("stop relay: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("relay did not shut down after cancellation")
		}
	})

	firstListener := waitForOutboxListener(t, pool, 0)
	var terminated bool
	if err := pool.QueryRow(ctx, "SELECT pg_terminate_backend($1)", firstListener).Scan(&terminated); err != nil || !terminated {
		t.Fatalf("terminate listener %d: terminated=%v, err=%v", firstListener, terminated, err)
	}
	select {
	case <-logs.failed:
	case <-time.After(5 * time.Second):
		t.Fatal("relay did not report the terminated listener")
	}

	// Hold the listener before reconnecting. No listener receives either commit.
	// The first event must be found by polling, the second by the reconnect scan
	// before the next five-second poll can find it.
	polled := enqueueRelayEvent(t, pool)
	waitForPublication(t, pool, polled, 7*time.Second)
	beforeNextPoll := time.Now().Add(4 * time.Second)
	recovered := enqueueRelayEvent(t, pool)
	close(logs.resume)
	waitForPublication(t, pool, recovered, time.Until(beforeNextPoll))
	waitForOutboxListener(t, pool, firstListener)

	notified := enqueueRelayEvent(t, pool)
	waitForPublication(t, pool, notified, time.Until(beforeNextPoll))
	stream, err := client.XRange(ctx, events.StreamName, "-", "+").Result()
	if err != nil {
		t.Fatalf("read published outbox stream: %v", err)
	}
	if len(stream) != 3 {
		t.Fatalf("published %d messages, want 3", len(stream))
	}
	for i, want := range []uuid.UUID{polled, recovered, notified} {
		message, err := events.ParseStreamEvent(stream[i])
		if err != nil || message.ID != want {
			t.Fatalf("message %d ID = %v, want %v, err=%v", i, message.ID, want, err)
		}
	}
}

// Pause only the listener goroutine so the test can separate polling from catch-up.
type pauseListenerRecovery struct {
	slog.Handler
	failed chan struct{}
	resume chan struct{}
}

func (handler *pauseListenerRecovery) Handle(ctx context.Context, record slog.Record) error {
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != "event" || attr.Value.String() != "outbox.listener.failed" {
			return true
		}
		select {
		case handler.failed <- struct{}{}:
		default:
		}
		select {
		case <-handler.resume:
		case <-ctx.Done():
		}
		return false
	})
	return handler.Handler.Handle(ctx, record)
}

func waitForOutboxListener(t *testing.T, pool *pgxpool.Pool, previous uint32) uint32 {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var pid uint32
		err := pool.QueryRow(ctx, `SELECT pid FROM pg_stat_activity
			WHERE datname = current_database() AND query = 'LISTEN outbox_events'
			AND state = 'idle' AND pid <> $1`, previous).Scan(&pid)
		if err == nil {
			return pid
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("find outbox listener: %v", err)
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatal("timed out waiting for a listening connection")
		}
	}
}

func enqueueRelayEvent(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	// Claim eligibility uses PostgreSQL time, which can differ from the Docker host clock.
	var occurredAt time.Time
	if err := pool.QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&occurredAt); err != nil {
		t.Fatalf("read database clock: %v", err)
	}
	id := uuid.New()
	if err := events.Insert(t.Context(), pool, events.Event{
		ID: id, Type: "relay.test.v1", AggregateType: "test", AggregateID: uuid.New(),
		Payload: []byte(`{}`), OccurredAt: occurredAt,
	}); err != nil {
		t.Fatalf("enqueue outbox event: %v", err)
	}
	return id
}

func waitForPublication(t *testing.T, pool *pgxpool.Pool, id uuid.UUID, timeout time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		var published bool
		if err := pool.QueryRow(ctx, `SELECT published_at IS NOT NULL FROM outbox_events WHERE id = $1`, id).Scan(&published); err != nil {
			t.Fatalf("check outbox publication: %v", err)
		}
		if published {
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			t.Fatalf("outbox event %s was not published within %v", id, timeout)
		}
	}
}
