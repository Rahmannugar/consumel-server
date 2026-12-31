// Package jobops exposes bounded, operator-only projections of durable work.
// It never reads payloads, provider responses, claim tokens or raw errors.
package jobops

import (
	"context"
	"errors"
	"time"

	"github.com/Rahmannugar/consumel-server/internal/infra/emaildelivery"
	"github.com/Rahmannugar/consumel-server/internal/infra/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Job struct {
	ID         uuid.UUID  `json:"id"`
	State      string     `json:"state"`
	Counter    int        `json:"count"`
	DueAt      time.Time  `json:"due_at"`
	LeaseUntil *time.Time `json:"lease_until,omitempty"`
}

type Report struct {
	Kind        string `json:"kind"`
	CounterName string `json:"counter"`
	Jobs        []Job  `json:"jobs"`
	Truncated   bool   `json:"truncated"`
}

var ErrNotFound = errors.New("job not found in retained active scope")

// List the oldest outstanding work. An exact ID lookup also admits terminal
// records while they are retained. Use database time just like the claimers.
const publications = `SELECT id, CASE
 WHEN published_at IS NOT NULL THEN 'published'
 WHEN publish_claimed_at + $2::interval > statement_timestamp() THEN 'publishing'
 WHEN publish_claimed_at IS NOT NULL THEN 'lease_expired'
 WHEN available_at > statement_timestamp() THEN 'scheduled'
 WHEN last_publish_error IS NOT NULL THEN 'retry_due'
 ELSE 'ready' END, publish_attempts,available_at,publish_claimed_at + $2::interval
 FROM outbox_events
 WHERE (($1::uuid IS NULL AND published_at IS NULL) OR id=$1)
 ORDER BY available_at,id LIMIT 51`

const deliveries = `SELECT id, CASE
 WHEN status IN ('delivered','failed','expired') THEN status
 WHEN coalesce(provider_message_id,'')<>'' THEN 'receipt_recorded'
 WHEN LEAST(expires_at,created_at+interval '24 hours')<=statement_timestamp() THEN 'expiry_due'
 WHEN status='processing' AND coalesce(processing_heartbeat_at,processing_started_at,updated_at)+$2::interval<=statement_timestamp() THEN 'lease_expired'
 WHEN status='retrying' AND next_attempt_at<=statement_timestamp() THEN 'retry_due'
 ELSE status END, attempts,next_attempt_at,
 CASE WHEN status='processing' THEN coalesce(processing_heartbeat_at,processing_started_at,updated_at)+$2::interval END
 FROM email_deliveries
 WHERE (($1::uuid IS NULL AND status IN ('pending','retrying','processing','failed')) OR id=$1)
 ORDER BY updated_at,id LIMIT 51`

const renewals = `SELECT a.balance_id,CASE
 WHEN a.next_period_at>statement_timestamp() THEN 'scheduled'
 WHEN a.renewal_claim_id IS NOT NULL AND a.retry_at>statement_timestamp() THEN 'processing'
 WHEN a.renewal_claim_id IS NOT NULL THEN 'lease_expired'
 WHEN a.retry_at>statement_timestamp() THEN 'retrying'
 WHEN a.retry_attempts>0 THEN 'retry_due' ELSE 'ready' END,
 a.retry_attempts,CASE WHEN renewal_claim_id IS NULL THEN greatest(a.next_period_at,a.retry_at) ELSE a.next_period_at END,
 CASE WHEN renewal_claim_id IS NOT NULL THEN a.retry_at END
 FROM recurring_allowances a
 JOIN balances b ON b.id=a.balance_id
 JOIN project_environment_meters m ON m.project_environment_id=b.project_environment_id AND m.meter_id=b.meter_id AND m.archived_at IS NULL
 JOIN project_environments e ON e.id=b.project_environment_id
 JOIN projects p ON p.id=e.project_id
 JOIN organizations o ON o.id=p.organization_id AND o.deleted_at IS NULL AND o.suspended_at IS NULL
 WHERE (($1::uuid IS NULL AND a.next_period_at<=statement_timestamp()) OR a.balance_id=$1)
 ORDER BY a.next_period_at,a.retry_at,a.id LIMIT 51`

func Inspect(ctx context.Context, pool *pgxpool.Pool, kind string, id *uuid.UUID) (Report, error) {
	var rows pgx.Rows
	var err error
	result := Report{Kind: kind, Jobs: []Job{}}
	switch kind {
	case "outbox":
		result.CounterName = "publish_attempts"
		rows, err = pool.Query(ctx, publications, id, events.PublishLease)
	case "email":
		result.CounterName = "delivery_attempts"
		rows, err = pool.Query(ctx, deliveries, id, emaildelivery.ProcessingLease)
	case "allowance":
		result.CounterName = "renewal_retries"
		rows, err = pool.Query(ctx, renewals, id)
	default:
		return Report{}, errors.New("choose outbox, email or allowance")
	}
	if err != nil {
		return Report{}, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(result.Jobs) == 50 {
			result.Truncated = true
			break
		}
		var job Job
		if err = rows.Scan(&job.ID, &job.State, &job.Counter, &job.DueAt, &job.LeaseUntil); err != nil {
			return Report{}, err
		}
		result.Jobs = append(result.Jobs, job)
	}
	if err = rows.Err(); err != nil {
		return Report{}, err
	}
	if id != nil && len(result.Jobs) == 0 {
		return Report{}, ErrNotFound
	}
	return result, nil
}
