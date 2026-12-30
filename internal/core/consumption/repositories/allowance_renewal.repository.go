package repositories

import (
	"context"
	"errors"

	consumptionmodels "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	consumptiondb "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories/generated"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func (r *AllowanceRepository) Renew(ctx context.Context, balanceID uuid.UUID) error {
	return r.renew(ctx, balanceID, pgtype.UUID{})
}

func (r *AllowanceRepository) RenewClaim(ctx context.Context, item consumptionmodels.AllowanceWork) error {
	return r.renew(ctx, item.BalanceID, pgtype.UUID{Bytes: item.ClaimID, Valid: true})
}

func (r *AllowanceRepository) renew(ctx context.Context, balanceID uuid.UUID, claim pgtype.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if claim.Valid {
		// Bound locks on the server even if a worker vanishes mid-transaction.
		if _, err = tx.Exec(ctx, "SET LOCAL transaction_timeout = '20s'"); err != nil {
			return err
		}
	}
	q := consumptiondb.New(tx)
	if _, err = q.ActiveAllowanceBalanceForUpdate(ctx, balanceID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if err = reconcileAllowanceClaim(ctx, tx, q, balanceID, claim); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *AllowanceRepository) Due(ctx context.Context, limit int) ([]consumptionmodels.AllowanceWork, error) {
	rows, err := consumptiondb.New(r.pool).DueAllowanceBalances(ctx, int32(limit))
	if err != nil {
		return nil, err
	}
	result := make([]consumptionmodels.AllowanceWork, 0, len(rows))
	for _, row := range rows {
		result = append(result, consumptionmodels.AllowanceWork{BalanceID: row.BalanceID, ClaimID: row.RenewalClaimID.Bytes, Attempt: int(row.RetryAttempts) + 1})
	}
	return result, nil
}

func (r *AllowanceRepository) Heartbeat(ctx context.Context, item consumptionmodels.AllowanceWork) error {
	n, err := consumptiondb.New(r.pool).HeartbeatAllowanceRenewal(ctx, consumptiondb.HeartbeatAllowanceRenewalParams{
		BalanceID: item.BalanceID, RenewalClaimID: pgtype.UUID{Bytes: item.ClaimID, Valid: true},
	})
	if err == nil && n == 0 {
		return consumptionmodels.ErrRenewalClaimLost
	}
	return err
}

func (r *AllowanceRepository) RetryLater(ctx context.Context, item consumptionmodels.AllowanceWork) error {
	n, err := consumptiondb.New(r.pool).DelayAllowanceRetry(ctx, consumptiondb.DelayAllowanceRetryParams{
		BalanceID: item.BalanceID, RenewalClaimID: pgtype.UUID{Bytes: item.ClaimID, Valid: true},
	})
	if err == nil && n == 0 {
		return consumptionmodels.ErrRenewalClaimLost
	}
	return err
}
