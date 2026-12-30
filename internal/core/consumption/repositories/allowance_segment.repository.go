package repositories

import (
	"context"
	"errors"
	"time"

	"github.com/Rahmannugar/consumel-server/internal/common/ids"
	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	db "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories/generated"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *AllowancePlanRepository) Segments(ctx context.Context, plan, after uuid.UUID, limit int) (models.SegmentPage, error) {
	rows, err := r.pool.Query(ctx, `SELECT s.id,s.name,s.version,(SELECT count(*) FROM allowance_segment_memberships a WHERE a.segment_id=s.id AND a.removed_at IS NULL)
 FROM allowance_segments s WHERE plan_id=$1 AND id>$2 AND archived_at IS NULL ORDER BY id LIMIT $3`, plan, after, limit+1)
	out := models.SegmentPage{Segments: []models.Segment{}}
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(out.Segments) == limit {
			cursor := out.Segments[limit-1].ID.String()
			out.NextCursor = &cursor
			break
		}
		var item models.Segment
		if err = rows.Scan(&item.ID, &item.Name, &item.Version, &item.MemberCount); err != nil {
			return out, err
		}
		out.Segments = append(out.Segments, item)
	}
	return out, rows.Err()
}

func (r *AllowancePlanRepository) Members(ctx context.Context, plan, segment, after uuid.UUID, limit int) (models.MemberPage, error) {
	out := models.MemberPage{Members: []models.SegmentMember{}}
	var exists bool
	if err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM allowance_segments WHERE plan_id=$1 AND id=$2 AND archived_at IS NULL)`, plan, segment).Scan(&exists); err != nil {
		return out, err
	}
	if !exists {
		return out, models.ErrSegmentMissing
	}
	rows, err := r.pool.Query(ctx, `SELECT a.id,c.customer_id,p.version=a.joined_version
 FROM allowance_segment_memberships a JOIN recurring_allowances p ON p.id=a.allowance_id
 JOIN balances b ON b.id=p.balance_id JOIN customers c ON c.id=b.customer_id
 JOIN allowance_plans pl ON pl.id=$1 AND pl.project_environment_id=b.project_environment_id AND pl.meter_id=b.meter_id
 WHERE a.segment_id=$2 AND a.id>$3 AND a.removed_at IS NULL ORDER BY a.id LIMIT $4`, plan, segment, after, limit+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var last uuid.UUID
	for rows.Next() {
		if len(out.Members) == limit {
			cursor := last.String()
			out.NextCursor = &cursor
			break
		}
		var item models.SegmentMember
		if err = rows.Scan(&last, &item.CustomerID, &item.Managed); err != nil {
			return out, err
		}
		out.Members = append(out.Members, item)
	}
	return out, rows.Err()
}

func (r *AllowancePlanRepository) CreateSegment(ctx context.Context, plan uuid.UUID, in models.SegmentCreate) (models.Segment, error) {
	var out models.Segment
	id, err := ids.New()
	if err != nil {
		return out, err
	}
	// The shared lock serializes creation with archival and plan publication.
	err = r.pool.QueryRow(ctx, `INSERT INTO allowance_segments(id,plan_id,name)
 SELECT $1,id,$2 FROM allowance_plans WHERE id=$3 AND version=$4 AND archived_at IS NULL FOR SHARE
 ON CONFLICT DO NOTHING RETURNING id,name,version`, id, in.Name, plan, in.Version).Scan(&out.ID, &out.Name, &out.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, models.ErrSegmentConflict
	}
	return out, err
}

func (r *AllowancePlanRepository) ArchiveSegment(ctx context.Context, plan, segment uuid.UUID, version int64) error {
	tag, err := r.pool.Exec(ctx, `UPDATE allowance_segments SET archived_at=clock_timestamp()
 WHERE id=$1 AND plan_id=$2 AND archived_at IS NULL AND version=$3
 AND NOT EXISTS(SELECT FROM allowance_segment_memberships WHERE segment_id=$1 AND removed_at IS NULL)`, segment, plan, version)
	if err == nil && tag.RowsAffected() != 1 {
		return models.ErrSegmentConflict
	}
	return err
}

func (r *AllowancePlanRepository) ChangeMembership(ctx context.Context, env uuid.UUID, plan models.AllowancePlan, segment uuid.UUID, source models.BalanceMutationSource, in models.MembershipChange) (models.Segment, error) {
	var result models.Segment
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return result, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	// A membership change and its allowance revision share a commit. The
	// segment version prevents a delayed removal from undoing a later rejoin.
	err = tx.QueryRow(ctx, `UPDATE allowance_segments SET version=version+1 WHERE id=$1 AND plan_id=$2 AND archived_at IS NULL AND version=$3 RETURNING id,name,version`, segment, plan.ID, in.Version).Scan(&result.ID, &result.Name, &result.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return result, models.ErrSegmentConflict
	}
	if err != nil {
		return result, err
	}
	q := db.New(tx)
	subject, err := balanceSubject(ctx, q, env, in.CustomerID, plan.MeterKey)
	if err != nil {
		return result, err
	}
	id, err := ids.New()
	if err != nil {
		return result, err
	}
	b, err := q.EnsureBalance(ctx, db.EnsureBalanceParams{ID: id, ProjectEnvironmentID: env, CustomerID: subject.CustomerID, MeterID: subject.MeterID})
	if err != nil {
		return result, err
	}
	if _, err = q.BalanceForUpdate(ctx, b.ID); err != nil {
		return result, err
	}
	locked, err := q.LockAllowancePlanByID(ctx, plan.ID)
	if err != nil {
		return result, err
	}
	if locked.ArchivedAt.Valid || locked.Version != in.PlanVersion {
		return result, models.ErrAllowancePlanConflict
	}
	if in.Action == "join" {
		err = joinSegment(ctx, tx, env, plan, segment, b.ID, source, in.CustomerID)
	} else {
		err = leaveSegment(ctx, tx, env, plan, segment, b.ID, source, in.CustomerID)
	}
	if err != nil {
		return result, err
	}
	err = tx.QueryRow(ctx, `SELECT count(*) FROM allowance_segment_memberships WHERE segment_id=$1 AND removed_at IS NULL`, segment).Scan(&result.MemberCount)
	if err != nil {
		return result, err
	}
	return result, tx.Commit(ctx)
}

func joinSegment(ctx context.Context, tx pgx.Tx, env uuid.UUID, plan models.AllowancePlan, segment, balance uuid.UUID, source models.BalanceMutationSource, customer string) error {
	q := db.New(tx)
	policy, err := q.AllowanceByBalance(ctx, balance)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		now, e := q.DatabaseTime(ctx)
		if e != nil {
			return e
		}
		_, err = assignPlanIfAbsent(ctx, tx, env, customer, source, plan, now.Time.UTC().Truncate(time.Minute))
	case err == nil:
		// Only a stop authored by a previous segment can be replaced automatically.
		var stopped bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM allowance_segment_memberships WHERE allowance_id=$1 AND stopped_version=$2)`, policy.ID, policy.Version).Scan(&stopped); err != nil {
			return err
		}
		if !stopped {
			return models.ErrSegmentConflict
		}
		input := models.AllowanceRequest{StartsAt: policy.AnchorAt.Time, Version: policy.Version}
		_, err = saveAllowanceInTx(ctx, tx, env, customer, plan.MeterKey, source, input, &models.AllowanceSourceRequest{PlanKey: &plan.Key}, 0, false)
	}
	if err != nil {
		return err
	}
	id, err := ids.New()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO allowance_segment_memberships(id,segment_id,allowance_id,joined_version,joined_by,joined_source)
 SELECT $1,$2,id,version,$3,$4 FROM recurring_allowances WHERE balance_id=$5`, id, segment, source.ActorID, source.Type, balance)
	return err
}

func leaveSegment(ctx context.Context, tx pgx.Tx, env uuid.UUID, plan models.AllowancePlan, segment, balance uuid.UUID, source models.BalanceMutationSource, customer string) error {
	q := db.New(tx)
	policy, err := q.AllowanceByBalance(ctx, balance)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrSegmentMissing
	}
	if err != nil {
		return err
	}
	var joined int64
	err = tx.QueryRow(ctx, `SELECT joined_version FROM allowance_segment_memberships WHERE segment_id=$1 AND allowance_id=$2 AND removed_at IS NULL`, segment, policy.ID).Scan(&joined)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrSegmentMissing
	}
	if err != nil {
		return err
	}
	var stopped *int64
	// A later explicit edit owns the customer's settings, including pending changes.
	if joined == policy.Version {
		input := models.AllowanceRequest{Version: policy.Version, StartsAt: policy.AnchorAt.Time}
		out, err := saveAllowanceInTx(ctx, tx, env, customer, plan.MeterKey, source, input, &models.AllowanceSourceRequest{}, 0, true)
		if err != nil {
			return err
		}
		stopped = &out.Version
	}
	_, err = tx.Exec(ctx, `UPDATE allowance_segment_memberships SET removed_at=clock_timestamp(),removed_by=$3,removed_source=$4,stopped_version=$5
 WHERE segment_id=$1 AND allowance_id=$2 AND removed_at IS NULL`, segment, policy.ID, source.ActorID, source.Type, stopped)
	return err
}
