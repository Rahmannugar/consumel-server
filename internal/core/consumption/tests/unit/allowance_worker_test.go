package unit_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Rahmannugar/consumel-server/internal/core/consumption/jobs"
	consumptionmodels "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
)

type blockedRenewal struct {
	failure error
	pulses  int
	retried bool
}

func (*blockedRenewal) Due(context.Context, int) ([]consumptionmodels.AllowanceWork, error) {
	return []consumptionmodels.AllowanceWork{{Attempt: 1}}, nil
}

func (*blockedRenewal) RenewClaim(ctx context.Context, _ consumptionmodels.AllowanceWork) error {
	<-ctx.Done()
	return ctx.Err()
}

func (r *blockedRenewal) Heartbeat(context.Context, consumptionmodels.AllowanceWork) error {
	r.pulses++
	return r.failure
}

func (r *blockedRenewal) RetryLater(context.Context, consumptionmodels.AllowanceWork) error {
	r.retried = true
	return nil
}

type renewalObserver struct {
	cancel context.CancelFunc
	result error
}

func (o *renewalObserver) Run(ctx context.Context, _ string, _ int, action func(context.Context) error) error {
	o.result = action(ctx)
	// Stop after the next scheduling decision.
	time.AfterFunc(time.Second, o.cancel)
	return o.result
}

func TestAllowanceWorkerStopsBlockedRenewal(t *testing.T) {
	for _, tc := range []struct {
		name                string
		pulseErr, errorWant error
		pulses              int
	}{
		{"lost ownership", consumptionmodels.ErrRenewalClaimLost, consumptionmodels.ErrRenewalClaimLost, 1},
		{"unreachable database", errors.New("unavailable"), consumptionmodels.ErrRenewalClaimLost, 1},
		{"hard timeout", nil, context.DeadlineExceeded, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				repo := &blockedRenewal{failure: tc.pulseErr}
				observer := &renewalObserver{cancel: cancel}
				worker := jobs.NewAllowanceWorker(repo, observer, slog.New(slog.DiscardHandler))
				if err := worker.Run(ctx); !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				if !errors.Is(observer.result, tc.errorWant) || repo.pulses != tc.pulses || repo.retried {
					t.Fatalf("renewal result=%v, heartbeats=%d, retried=%v", observer.result, repo.pulses, repo.retried)
				}
			})
		})
	}
}
