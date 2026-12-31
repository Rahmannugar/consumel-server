package emaildelivery

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrRecoveryUnavailable = errors.New("delivery is missing, terminal, active, not yet due or already dispatched recently")

// RecoverDispatch repairs a potentially lost stream handoff. Only the regular
// consumer can send mail, advance an attempt or record a provider outcome.
func RecoverDispatch(ctx context.Context, pool *pgxpool.Pool, id uuid.UUID) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// Serialize with claims, retry scheduling and other operators. Use a new
	// statement snapshot after locking so a waiting repair sees the winner.
	var locked uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM email_deliveries WHERE id=$1 FOR UPDATE`, id).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrRecoveryUnavailable
	}
	if err != nil {
		return err
	}
	var now time.Time
	err = tx.QueryRow(ctx, `SELECT statement_timestamp() FROM email_deliveries d
 WHERE id=$1 AND status IN ('pending','retrying','processing')
 AND next_attempt_at<=statement_timestamp()
 AND LEAST(expires_at,created_at+interval '24 hours')>statement_timestamp()
 AND coalesce(provider_message_id,'')=''
 AND (status<>'processing' OR coalesce(processing_heartbeat_at,processing_started_at,updated_at)<=statement_timestamp()-$2::interval)
 AND NOT EXISTS (SELECT FROM outbox_events o
    WHERE o.aggregate_id=d.id AND aggregate_type='email_delivery' AND event_type='email.delivery.queued.v1'
    AND (published_at IS NULL OR published_at>statement_timestamp()-$3::interval))`, id, ProcessingLease, 2*claimIdle).Scan(&now)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrRecoveryUnavailable
	}
	if err != nil {
		return err
	}
	if err = insertEvent(ctx, tx, id, now); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
