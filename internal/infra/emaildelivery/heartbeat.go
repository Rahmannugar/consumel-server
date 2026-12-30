package emaildelivery

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	heartbeatInterval = 5 * time.Second
	heartbeatTimeout  = 3 * time.Second
	// A responsive goroutine cannot keep a stalled send leased forever.
	// Leave headroom for provider pacing and the 10s HTTP timeout.
	sendTimeout = 45 * time.Second
)

var errLeaseLost = errors.New("email delivery lease lost")

func (consumer *Consumer) sendWithHeartbeat(parent context.Context, item delivery) (string, error) {
	deadline, stop := context.WithTimeout(parent, sendTimeout)
	defer stop()
	ctx, cancel := context.WithDeadline(deadline, item.ExpiresAt)
	defer cancel()

	payload, err := consumer.prepare(ctx, item)
	if err != nil {
		return "", err
	}

	// Join the monitor before checkpointing. A renewal failure cancels the
	// in-flight HTTP call and leaves Redis pending for another worker.
	done := make(chan error, 1)
	go func() {
		err := consumer.heartbeat(ctx, item)
		done <- err
		cancel()
	}()
	rendered := payload.Rendered
	providerID, sendErr := consumer.sender.Send(ctx, payload.Recipient, rendered.Subject,
		rendered.Text, rendered.HTML, "email-delivery/"+item.ID.String())
	cancel()
	if err := <-done; err != nil {
		return "", err
	}
	if sendErr != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "", context.DeadlineExceeded
	}
	return providerID, sendErr
}

func (consumer *Consumer) heartbeat(ctx context.Context, item delivery) error {
	ticker := time.NewTicker(heartbeatInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			pulse, cancel := context.WithTimeout(ctx, heartbeatTimeout)
			tag, err := consumer.pool.Exec(pulse, `UPDATE email_deliveries
				SET processing_heartbeat_at = clock_timestamp()
				WHERE id = $1 AND processing_claim_id = $2 AND status = 'processing'
				AND processing_heartbeat_at > clock_timestamp() - $3::interval
				AND expires_at > clock_timestamp()`, item.ID, item.ClaimID, processingLease)
			cancel()
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				return fmt.Errorf("%w: heartbeat: %w", errLeaseLost, err)
			}
			if tag.RowsAffected() != 1 {
				return errLeaseLost
			}
		}
	}
}

// Freeze the first rendering before crossing the network. Relative expiry
// text and template edits must not change the body under a reused Resend key.
func (consumer *Consumer) prepare(ctx context.Context, item delivery) (Payload, error) {
	payload, err := consumer.queue.Decrypt(item.ID, item.Nonce, item.Ciphertext)
	if err != nil || payload.Rendered != nil {
		return payload, err
	}
	rendered, err := render(item.Template, payload, time.Now().UTC())
	if err != nil {
		return Payload{}, err
	}
	payload.Rendered = &rendered
	ciphertext, nonce, err := consumer.queue.encrypt(item.ID, payload)
	if err != nil {
		return Payload{}, err
	}
	persist, cancel := context.WithTimeout(ctx, heartbeatTimeout)
	defer cancel()
	tag, err := consumer.pool.Exec(persist, `UPDATE email_deliveries
		SET encrypted_payload = $3, payload_nonce = $4
		WHERE id = $1 AND processing_claim_id = $2 AND status = 'processing'
		AND processing_heartbeat_at > clock_timestamp() - $5::interval
		AND expires_at > clock_timestamp()`, item.ID, item.ClaimID, ciphertext, nonce, processingLease)
	if err != nil {
		return Payload{}, fmt.Errorf("%w: persist rendering: %w", errLeaseLost, err)
	}
	if tag.RowsAffected() != 1 {
		return Payload{}, errLeaseLost
	}
	return payload, nil
}
