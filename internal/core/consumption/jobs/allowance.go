package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	consumptionmodels "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"golang.org/x/sync/errgroup"
)

// These short database transactions use two slots, leaving capacity for the
// worker's independent email and event pools. Each poll selects only work that
// can start immediately; the balance lock and period key make overlap safe.
const allowanceConcurrency = 2
const allowancePollInterval = 15 * time.Second

type AllowanceRepository interface {
	Due(context.Context, int) ([]consumptionmodels.AllowanceWork, error)
	RenewClaim(context.Context, consumptionmodels.AllowanceWork) error
	Heartbeat(context.Context, consumptionmodels.AllowanceWork) error
	RetryLater(context.Context, consumptionmodels.AllowanceWork) error
}
type JobObserver interface {
	Run(context.Context, string, int, func(context.Context) error) error
}
type AllowanceWorker struct {
	repository AllowanceRepository
	observer   JobObserver
	logger     *slog.Logger
}

func NewAllowanceWorker(repository AllowanceRepository, observer JobObserver, logger *slog.Logger) *AllowanceWorker {
	return &AllowanceWorker{repository: repository, observer: observer, logger: logger}
}
func (w *AllowanceWorker) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		batchCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		work, err := w.repository.Due(batchCtx, allowanceConcurrency)
		if err != nil && ctx.Err() == nil {
			w.logger.ErrorContext(ctx, "Could not find due allowances", "event", "allowance.renew.scan.failed", "error_category", "database_unavailable")
		}
		group, groupCtx := errgroup.WithContext(batchCtx)
		for _, item := range work {
			group.Go(func() error {
				err := w.observer.Run(groupCtx, item.BalanceID.String(), item.Attempt, func(jobCtx context.Context) error { return w.renew(jobCtx, item) })
				if err != nil && groupCtx.Err() == nil && !errors.Is(err, consumptionmodels.ErrRenewalClaimLost) {
					if retryErr := w.repository.RetryLater(groupCtx, item); errors.Is(retryErr, consumptionmodels.ErrRenewalClaimLost) {
						return nil
					} else if retryErr != nil {
						w.logger.ErrorContext(groupCtx, "Could not schedule allowance retry", "event", "allowance.renew.retry.failed", "job_id", item.BalanceID.String(), "attempt", item.Attempt, "error_category", "database_unavailable")
					} else {
						w.logger.WarnContext(groupCtx, "Allowance renewal will retry", "event", "allowance.renew.retry", "job_id", item.BalanceID.String(), "attempt", item.Attempt, "retry_after_seconds", 60)
					}
				}
				return nil
			})
		}
		_ = group.Wait()
		cancel()
		if err == nil && len(work) == allowanceConcurrency {
			continue
		}
		timer := time.NewTimer(allowancePollInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

// The batch deadline bounds total runtime even while heartbeats succeed.
// Losing ownership cancels lock waits and any uncommitted issuance.
func (w *AllowanceWorker) renew(ctx context.Context, item consumptionmodels.AllowanceWork) error {
	jobCtx, stop := context.WithCancelCause(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-jobCtx.Done():
				return
			case <-ticker.C:
				heartbeatCtx, cancel := context.WithTimeout(jobCtx, 2*time.Second)
				err := w.repository.Heartbeat(heartbeatCtx, item)
				cancel()
				if err != nil {
					if jobCtx.Err() == nil && !errors.Is(err, consumptionmodels.ErrRenewalClaimLost) {
						w.logger.WarnContext(jobCtx, "Allowance heartbeat failed", "event", "allowance.renew.heartbeat.failed", "job_id", item.BalanceID.String(), "error_category", "database_unavailable")
					}
					stop(consumptionmodels.ErrRenewalClaimLost)
					return
				}
			}
		}
	}()
	err := w.repository.RenewClaim(jobCtx, item)
	stop(nil)
	<-done
	if err != nil && errors.Is(context.Cause(jobCtx), consumptionmodels.ErrRenewalClaimLost) {
		return consumptionmodels.ErrRenewalClaimLost
	}
	return err
}
