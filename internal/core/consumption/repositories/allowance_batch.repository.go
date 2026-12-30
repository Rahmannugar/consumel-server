package repositories

import (
	"context"
	"errors"
	"time"

	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	db "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories/generated"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	errAlreadyAssigned    = errors.New("allowance already follows plan")
	errProtectedAllowance = errors.New("existing allowance is protected")
)

// The retained association also survives an override. Only the latest
// revision tells us whether the customer is still scheduled to inherit.
func existingAssignment(ctx context.Context, q *db.Queries, policy db.RecurringAllowance, planID uuid.UUID) error {
	if !policy.AssignedPlanID.Valid || policy.AssignedPlanID.Bytes != planID {
		return errProtectedAllowance
	}
	latest, err := q.AllowanceRevisionByVersion(ctx, db.AllowanceRevisionByVersionParams{AllowanceID: policy.ID, Version: policy.Version})
	if err != nil {
		return err
	}
	if latest.SourceKind == "plan" && latest.PlanID.Valid && latest.PlanID.Bytes == planID {
		return errAlreadyAssigned
	}
	return errProtectedAllowance
}

func (r *AllowancePlanRepository) AssignIfAbsent(ctx context.Context, env uuid.UUID, customer string, source models.BalanceMutationSource, plan models.AllowancePlan, startsAt time.Time) (string, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	status, err := assignPlanIfAbsent(ctx, tx, env, customer, source, plan, startsAt)
	if err != nil || status != "assigned" {
		return status, err
	}
	return status, tx.Commit(ctx)
}

// The caller owns the transaction. Lock balance before plan, matching edits,
// and check the requested plan version again after waiting for publishers.
func assignPlanIfAbsent(ctx context.Context, tx pgx.Tx, env uuid.UUID, customer string, source models.BalanceMutationSource, plan models.AllowancePlan, startsAt time.Time) (string, error) {
	if plan.Version < 1 || !validAllowanceActor(source) {
		return "", models.ErrAllowancePlanInvalid
	}
	_, err := saveAllowanceInTx(ctx, tx, env, customer, plan.MeterKey, source, models.AllowanceRequest{StartsAt: startsAt}, &models.AllowanceSourceRequest{PlanKey: &plan.Key, StartsAt: startsAt}, plan.Version, false)
	switch {
	case errors.Is(err, errAlreadyAssigned):
		return "already_assigned", nil
	case errors.Is(err, errProtectedAllowance):
		return "protected", nil
	case err != nil:
		return "", err
	default:
		return "assigned", nil
	}
}
