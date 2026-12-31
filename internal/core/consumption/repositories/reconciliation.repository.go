package repositories

import (
	"context"
	"errors"
	"math"

	"github.com/Rahmannugar/consumel-server/internal/common/ids"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	consumptiondb "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories/generated"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ReconciliationRepository struct{ pool *pgxpool.Pool }

func NewReconciliationRepository(pool *pgxpool.Pool) *ReconciliationRepository {
	return &ReconciliationRepository{pool}
}

func (r *ReconciliationRepository) Get(ctx context.Context, env, event uuid.UUID) (models.Reconciliation, error) {
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return models.Reconciliation{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	plan, err := planReconciliation(ctx, tx, env, event, false)
	return plan.receipt, err
}

func (r *ReconciliationRepository) Reconcile(ctx context.Context, env, event uuid.UUID, source models.BalanceMutationSource, input models.ReconciliationRequest) (models.Reconciliation, bool, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return models.Reconciliation{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	plan, err := planReconciliation(ctx, tx, env, event, true)
	if err != nil {
		return models.Reconciliation{}, false, err
	}
	switch plan.receipt.Status {
	case "reconciled":
		if *plan.receipt.Reason != input.Reason {
			return models.Reconciliation{}, false, models.ErrReconciliationConflict
		}
		return plan.receipt, true, nil
	case "review_required":
		return models.Reconciliation{}, false, models.ErrReconciliationReview
	}
	if err := plan.apply(ctx, tx, env, source, input.Reason); err != nil {
		return models.Reconciliation{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return models.Reconciliation{}, false, err
	}
	return plan.receipt, false, nil
}

type reconciliationPlan struct {
	receipt   models.Reconciliation
	balanceID *uuid.UUID
}

func (p reconciliationPlan) review(code string) (reconciliationPlan, error) {
	p.receipt.Status = "review_required"
	p.receipt.ReviewCode = &code
	p.receipt.RestoredQuantity = 0
	p.receipt.ExpiredQuantity = 0
	return p, nil
}

// A preview uses one read-only snapshot. Writers serialize on the original
// event before looking for a receipt, then take the shared balance lock.
func planReconciliation(ctx context.Context, tx pgx.Tx, env, event uuid.UUID, write bool) (reconciliationPlan, error) {
	var p reconciliationPlan
	v := &p.receipt
	v.EventID = event
	var status string
	var debit, version int64
	query := `SELECT status,requested_quantity,balance_debited,balance_id,reset_version
 FROM consumption_operations WHERE project_environment_id=$1 AND id=$2 AND status <> 'pending'`
	if write {
		query += " FOR UPDATE"
	}
	err := tx.QueryRow(ctx, query, env, event).Scan(&status, &v.Quantity, &debit, &p.balanceID, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, models.ErrReconciliationNotFound
	}
	if err != nil {
		return p, err
	}
	if status != "accepted" {
		return p, models.ErrReconciliationDenied
	}
	err = tx.QueryRow(ctx, `SELECT restored_quantity,expired_quantity,unfunded_quantity,reason,source_type,source_id,created_at
 FROM consumption_reconciliations WHERE operation_id=$1`, event).Scan(&v.RestoredQuantity, &v.ExpiredQuantity, &v.UnfundedQuantity, &v.Reason, &v.SourceType, &v.SourceID, &v.ReconciledAt)
	if err == nil {
		v.Status = "reconciled"
		return p, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return p, err
	}
	v.Status = "eligible"
	v.UnfundedQuantity = v.Quantity - debit
	if debit == 0 {
		p.balanceID = nil
		return p, nil
	}
	if p.balanceID == nil {
		return p.review("allocation_missing")
	}
	q := consumptiondb.New(tx)
	if write {
		b, err := q.BalanceForUpdate(ctx, *p.balanceID)
		if err != nil {
			return p, err
		}
		if b.ResetVersion != version {
			return p.review("balance_reset")
		}
		if err := reconcileAllowance(ctx, tx, q, b.ID); err != nil {
			if errors.Is(err, models.ErrBalanceOverflow) {
				return p.review("overflow")
			}
			return p, err
		}
	} else if _, err := q.CaptureEntitlementTime(ctx); err != nil {
		return p, err
	}
	return p.checkAllocations(ctx, tx, debit, version)
}

func (p reconciliationPlan) checkAllocations(ctx context.Context, tx pgx.Tx, debit, version int64) (reconciliationPlan, error) {
	var current int64
	var valid bool
	v := &p.receipt
	err := tx.QueryRow(ctx, `SELECT b.reset_version,
 COALESCE(sum(a.quantity) FILTER (WHERE g.expires_at IS NULL OR g.expires_at > consumption_entitlement_time()),0)::bigint,
 COALESCE(sum(a.quantity) FILTER (WHERE g.expires_at <= consumption_entitlement_time()),0)::bigint,
 COALESCE(bool_and(g.id IS NOT NULL AND g.granted_quantity-g.remaining_quantity >= a.quantity),false)
 FROM balances b
 LEFT JOIN consumption_grant_allocations a ON a.consumption_operation_id=$1
 LEFT JOIN entitlement_grants g ON g.id=a.entitlement_grant_id AND g.balance_id=b.id
 WHERE b.id=$2 GROUP BY b.id`, v.EventID, *p.balanceID).Scan(&current, &v.RestoredQuantity, &v.ExpiredQuantity, &valid)
	if err != nil {
		return p, err
	}
	if current != version {
		return p.review("balance_reset")
	}
	if !valid || v.RestoredQuantity+v.ExpiredQuantity != debit {
		return p.review("allocation_missing")
	}
	summary, err := consumptiondb.New(tx).ActiveEntitlementSummary(ctx, *p.balanceID)
	if err != nil {
		return p, err
	}
	if summary.Quantity > math.MaxInt64-v.RestoredQuantity {
		return p.review("overflow")
	}
	return p, nil
}

func (p *reconciliationPlan) apply(ctx context.Context, tx pgx.Tx, env uuid.UUID, source models.BalanceMutationSource, reason string) error {
	v := &p.receipt
	var resulting *int64
	if p.balanceID != nil {
		_, err := tx.Exec(ctx, `UPDATE entitlement_grants g SET remaining_quantity=g.remaining_quantity+a.quantity,updated_at=consumption_entitlement_time()
 FROM consumption_grant_allocations a WHERE a.consumption_operation_id=$1 AND g.id=a.entitlement_grant_id
 AND g.balance_id=$2 AND (g.expires_at IS NULL OR g.expires_at>consumption_entitlement_time())`, v.EventID, *p.balanceID)
		if err != nil {
			return err
		}
		b, err := consumptiondb.New(tx).RefreshBalanceProjection(ctx, *p.balanceID)
		if err != nil {
			return err
		}
		resulting = &b.Quantity
	}
	id, err := ids.New()
	if err != nil {
		return err
	}
	outbox, err := ids.New()
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `INSERT INTO consumption_reconciliations
 (id,operation_id,balance_id,restored_quantity,expired_quantity,unfunded_quantity,resulting_quantity,reason,source_type,source_id)
 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING created_at`, id, v.EventID, p.balanceID, v.RestoredQuantity, v.ExpiredQuantity, v.UnfundedQuantity, resulting, reason, source.Type, source.ActorID).Scan(&v.ReconciledAt)
	if err != nil {
		return err
	}
	v.Status = "reconciled"
	v.Reason = &reason
	v.SourceType = &source.Type
	v.SourceID = &source.ActorID
	return insertConsumptionOutbox(ctx, tx, outbox, v.EventID, env, "usage.reconciled.v1", *v.ReconciledAt)
}
