// Package retention removes finished transport and job records. Business
// history and idempotency records have separate lifecycles.
package retention

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const batchSize = 500

type Observer interface {
	Run(context.Context, string, int, func(context.Context) error) error
}

type Worker struct {
	pool     *pgxpool.Pool
	observer Observer
	logger   *slog.Logger
}

func New(pool *pgxpool.Pool, observer Observer, logger *slog.Logger) *Worker {
	return &Worker{pool: pool, observer: observer, logger: logger}
}

// Each pass is one bounded database statement. The row locks are its only
// claims. A disconnect rolls back unfinished deletes and releases the locks.
func (w *Worker) Sweep(ctx context.Context) (int, int, error) {
	var events, deliveries int
	err := w.pool.QueryRow(ctx, `WITH publications AS (
   SELECT id FROM outbox_events
   WHERE published_at < now() - interval '168 hours'
   ORDER BY published_at, id LIMIT $1 FOR UPDATE SKIP LOCKED
 ), jobs AS (
   SELECT id FROM email_deliveries
   WHERE status IN ('delivered','failed','expired') AND updated_at < now() - interval '168 hours'
   ORDER BY updated_at, id LIMIT $1 FOR UPDATE SKIP LOCKED
 ), removed_events AS (
   DELETE FROM outbox_events USING publications WHERE outbox_events.id = publications.id RETURNING 1
 ), removed_jobs AS (
   DELETE FROM email_deliveries USING jobs WHERE email_deliveries.id = jobs.id RETURNING 1
 )
 SELECT (SELECT count(*) FROM removed_events), (SELECT count(*) FROM removed_jobs)`, batchSize).Scan(&events, &deliveries)
	return events, deliveries, err
}

func (w *Worker) Run(ctx context.Context) error {
	// Defer the first sweep so startup does not contend with job recovery.
	timer := time.NewTimer(time.Minute)
	defer timer.Stop()
	attempt := 1
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		}
		delay := time.Hour
		pass, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := w.observer.Run(pass, "finished-records", attempt, func(job context.Context) error {
			events, deliveries, err := w.Sweep(job)
			if err != nil {
				return err
			}
			if events == batchSize || deliveries == batchSize {
				delay = time.Second
			}
			w.logger.InfoContext(job, "Removed finished worker records", "event", "worker.retention.removed", "publications", events, "deliveries", deliveries)
			return nil
		})
		cancel()
		if err != nil && ctx.Err() == nil {
			attempt++
			delay = time.Minute
			w.logger.WarnContext(ctx, "Worker cleanup will retry", "event", "worker.retention.retry", "attempt", attempt, "retry_after_seconds", 60)
		} else {
			attempt = 1
		}
		timer.Reset(delay)
	}
}
