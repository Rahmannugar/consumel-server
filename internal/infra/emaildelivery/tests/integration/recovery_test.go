//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Rahmannugar/authlier/emailverification"
	"github.com/Rahmannugar/consumel-server/internal/infra/database/testdb"
	"github.com/Rahmannugar/consumel-server/internal/infra/emaildelivery"
	"github.com/Rahmannugar/consumel-server/internal/infra/events"
)

type providerRequest struct {
	recipient, subject, text, html, key string
}

type interruptedSender struct {
	started  chan providerRequest
	stopped  chan struct{}
	original bool
}

func (sender interruptedSender) Send(ctx context.Context, recipient, subject, text, html, key string) (string, error) {
	sender.started <- providerRequest{recipient, subject, text, html, key}
	if sender.original {
		<-ctx.Done()
		close(sender.stopped)
		// Even a late provider response must not overwrite the successor.
		return "stale-response", nil
	}
	select {
	case <-sender.stopped:
		return "provider-receipt", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func TestEmailLeaseTakeover(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pool := testdb.OpenMigratedDatabase(t)
	client := openRedis(t)
	queue, err := emaildelivery.NewQueue(pool, bytes.Repeat([]byte{0x31}, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err := queue.SendVerification(ctx, emailverification.Message{
		UserID: "recovery", Email: "recovery@example.com", Code: "123456", ExpiresAt: time.Now().Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}

	workerDone := make(chan error, 2)
	started := make(chan providerRequest, 4)
	stopped := make(chan struct{})
	startWorker := func(name string) {
		t.Helper()
		consumer, err := emaildelivery.NewConsumer(pool, client, queue, interruptedSender{started, stopped, name == "original"}, name, 1, slog.New(slog.NewTextHandler(io.Discard, nil)))
		if err != nil {
			t.Fatal(err)
		}
		go func() { workerDone <- consumer.Run(ctx) }()
	}
	nextRequest := func() providerRequest {
		t.Helper()
		select {
		case req := <-started:
			return req
		case err := <-workerDone:
			t.Fatalf("unexpected worker exit: %v", err)
		case <-time.After(10 * time.Second):
			t.Fatal("expected a provider request")
		}
		return providerRequest{}
	}
	duplicateOutboxEvent(t, pool, client)
	startWorker("original")
	original := nextRequest()
	duplicateOutboxEvent(t, pool, client)

	waitFor(t, 10*time.Second, func() bool {
		var refreshed bool
		if err := pool.QueryRow(ctx, `SELECT processing_heartbeat_at > processing_started_at FROM email_deliveries`).Scan(&refreshed); err != nil {
			t.Fatal(err)
		}
		return refreshed
	})
	// The one active slot cannot prefetch even one more message.
	pending, err := client.XPending(ctx, events.StreamName, "email-deliveries").Result()
	if err != nil || pending.Count != 1 {
		t.Fatalf("pending with one busy slot: %v (%v)", pending, err)
	}

	// Age both clocks without sleeping for the entire lease. Redis alone
	// cannot grant a worker permission to call the provider.
	if err := client.Do(ctx, "XCLAIM", events.StreamName, "email-deliveries", "original", 0, pending.Lower, "IDLE", 60000, "JUSTID").Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE email_deliveries SET
		processing_started_at=now()-interval '2 minutes', processing_heartbeat_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	startWorker("replacement")
	if recovered := nextRequest(); recovered != original {
		t.Fatal("reclaimed send changed the provider request")
	}
	waitFor(t, 10*time.Second, func() bool {
		var settled bool
		if err := pool.QueryRow(ctx, `SELECT status='delivered' AND attempts=1
			AND provider_message_id='provider-receipt' AND processing_heartbeat_at IS NULL
			AND processing_claim_id IS NULL FROM email_deliveries`).Scan(&settled); err != nil {
			t.Fatal(err)
		}
		pending, err := client.XPending(ctx, events.StreamName, "email-deliveries").Result()
		if err != nil {
			t.Fatal(err)
		}
		return settled && pending.Count == 0
	})

	// Reconcile a durable receipt after an interruption, even after expiry.
	if _, err := pool.Exec(ctx, `UPDATE email_deliveries SET status='processing',expires_at=now()-interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	duplicateOutboxEvent(t, pool, client)
	waitFor(t, 5*time.Second, func() bool {
		var settled bool
		if err := pool.QueryRow(ctx, `SELECT status='delivered' AND attempts=1 FROM email_deliveries`).Scan(&settled); err != nil {
			t.Fatal(err)
		}
		return settled
	})
	cancel()
	for range 2 {
		select {
		case err := <-workerDone:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("worker failed to stop")
		}
	}
	if len(started) > 0 {
		t.Fatal("unnecessary provider replay")
	}
}
