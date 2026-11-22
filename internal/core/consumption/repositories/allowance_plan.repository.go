package repositories

import (
	"context"
	"errors"

	"github.com/Rahmannugar/consumel-server/internal/common/ids"
	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	db "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories/generated"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

type AllowancePlanRepository struct{ pool *pgxpool.Pool }

func NewAllowancePlanRepository(pool *pgxpool.Pool) *AllowancePlanRepository {
	return &AllowancePlanRepository{pool: pool}
}
func validAllowanceActor(source models.BalanceMutationSource) bool {
	return source.ActorID != uuid.Nil && (source.Type == models.BalanceSourceAPIKey || source.Type == models.BalanceSourceDashboardUser)
}
func (r *AllowancePlanRepository) Create(ctx context.Context, env uuid.UUID, source models.BalanceMutationSource, input models.AllowancePlanCreateRequest) (models.AllowancePlan, error) {
	input, err := input.Validate()
	if err != nil {
		return models.AllowancePlan{}, err
	}
	if !validAllowanceActor(source) {
		return models.AllowancePlan{}, models.ErrAllowancePlanInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return models.AllowancePlan{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	meter, err := q.AllowancePlanMeter(ctx, db.AllowancePlanMeterParams{ProjectEnvironmentID: env, MeterKey: input.MeterKey})
	if errors.Is(err, pgx.ErrNoRows) {
		return models.AllowancePlan{}, models.ErrBalanceSubjectNotFound
	}
	if err != nil {
		return models.AllowancePlan{}, err
	}
	id, err := ids.New()
	if err != nil {
		return models.AllowancePlan{}, err
	}
	p, err := q.CreateAllowancePlan(ctx, db.CreateAllowancePlanParams{ID: id, ProjectEnvironmentID: env, MeterID: meter, PlanKey: input.Key, Name: input.Name, IntervalUnit: input.IntervalUnit, IntervalCount: input.IntervalCount})
	if err != nil {
		var pgerr *pgconn.PgError
		if errors.As(err, &pgerr) && pgerr.Code == "23505" {
			return models.AllowancePlan{}, models.ErrAllowancePlanConflict
		}
		return models.AllowancePlan{}, err
	}
	if err = q.InsertAllowancePlanRevision(ctx, db.InsertAllowancePlanRevisionParams{PlanID: p.ID, Version: 1, Name: input.Name, Quantity: input.Quantity, RolloverCap: input.RolloverCap, Enabled: input.Enabled, SourceType: source.Type, SourceID: source.ActorID, CreatedAt: p.CreatedAt}); err != nil {
		return models.AllowancePlan{}, err
	}
	row, err := q.AllowancePlanByKey(ctx, db.AllowancePlanByKeyParams{ProjectEnvironmentID: env, PlanKey: input.Key})
	if err != nil {
		return models.AllowancePlan{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return models.AllowancePlan{}, err
	}
	return allowancePlanView(row), nil
}
func (r *AllowancePlanRepository) Update(ctx context.Context, env uuid.UUID, key string, source models.BalanceMutationSource, input models.AllowancePlanUpdateRequest) (models.AllowancePlan, error) {
	valid, err := input.Validate(key)
	if err != nil || !validAllowanceActor(source) {
		return models.AllowancePlan{}, models.ErrAllowancePlanInvalid
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return models.AllowancePlan{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	p, err := q.LockAllowancePlanForUpdate(ctx, db.LockAllowancePlanForUpdateParams{ProjectEnvironmentID: env, PlanKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return models.AllowancePlan{}, models.ErrAllowancePlanNotFound
	}
	if err != nil {
		return models.AllowancePlan{}, err
	}
	if p.Version != input.Version {
		return models.AllowancePlan{}, models.ErrAllowancePlanConflict
	}
	// Publish after acquiring the plan lock; transaction-start timestamps can
	// otherwise backdate a waiting editor across an already committed renewal.
	p, err = q.UpdateAllowancePlan(ctx, db.UpdateAllowancePlanParams{ID: p.ID, Name: valid.Name})
	if err != nil {
		return models.AllowancePlan{}, err
	}
	if err = q.InsertAllowancePlanRevision(ctx, db.InsertAllowancePlanRevisionParams{PlanID: p.ID, Version: p.Version, Name: valid.Name, Quantity: input.Quantity, RolloverCap: input.RolloverCap, Enabled: input.Enabled, SourceType: source.Type, SourceID: source.ActorID, CreatedAt: p.UpdatedAt}); err != nil {
		return models.AllowancePlan{}, err
	}
	row, err := q.AllowancePlanByKey(ctx, db.AllowancePlanByKeyParams{ProjectEnvironmentID: env, PlanKey: key})
	if err != nil {
		return models.AllowancePlan{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return models.AllowancePlan{}, err
	}
	return allowancePlanView(row), nil
}
func (r *AllowancePlanRepository) Get(ctx context.Context, env uuid.UUID, key string) (models.AllowancePlan, error) {
	row, err := db.New(r.pool).AllowancePlanByKey(ctx, db.AllowancePlanByKeyParams{ProjectEnvironmentID: env, PlanKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return models.AllowancePlan{}, models.ErrAllowancePlanNotFound
	}
	if err != nil {
		return models.AllowancePlan{}, err
	}
	return allowancePlanView(row), nil
}
func (r *AllowancePlanRepository) List(ctx context.Context, env uuid.UUID, meter string, cursor *models.OperationListCursor, limit int) (models.AllowancePlans, error) {
	if limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	params := db.ListAllowancePlansParams{EnvironmentID: env, MeterKey: meter, PageSize: int32(limit + 1)}
	if cursor != nil {
		params.BeforeCreated = timestamp(&cursor.CreatedAt)
		params.BeforeID = pgtype.UUID{Bytes: cursor.ID, Valid: true}
	}
	rows, err := db.New(r.pool).ListAllowancePlans(ctx, params)
	if err != nil {
		return models.AllowancePlans{}, err
	}
	result := models.AllowancePlans{Plans: make([]models.AllowancePlan, 0, min(limit, len(rows)))}
	for i, row := range rows {
		if i == limit {
			last := result.Plans[i-1]
			encoded := models.EncodeOperationCursor(models.OperationListCursor{CreatedAt: last.CreatedAt, ID: last.ID})
			result.NextCursor = &encoded
			break
		}
		result.Plans = append(result.Plans, models.AllowancePlan{ID: row.ID, Key: row.PlanKey, Name: row.Name, MeterKey: row.MeterKey, IntervalUnit: row.IntervalUnit, IntervalCount: row.IntervalCount, Quantity: row.Quantity, RolloverCap: row.RolloverCap, Enabled: row.Enabled, Version: row.Version, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time})
	}
	return result, nil
}
func (r *AllowancePlanRepository) Archive(ctx context.Context, env uuid.UUID, key string, version int64) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)
	p, err := q.LockAllowancePlanForUpdate(ctx, db.LockAllowancePlanForUpdateParams{ProjectEnvironmentID: env, PlanKey: key})
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrAllowancePlanNotFound
	}
	if err != nil {
		return err
	}
	if p.Version != version {
		return models.ErrAllowancePlanConflict
	}
	used, err := q.AllowancePlanInUse(ctx, pgtype.UUID{Bytes: p.ID, Valid: true})
	if err != nil {
		return err
	}
	if used {
		return models.ErrAllowancePlanInUse
	}
	if err = q.ArchiveAllowancePlan(ctx, p.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func allowancePlanView(row db.AllowancePlanByKeyRow) models.AllowancePlan {
	return models.AllowancePlan{ID: row.ID, Key: row.PlanKey, Name: row.Name, MeterKey: row.MeterKey, IntervalUnit: row.IntervalUnit, IntervalCount: row.IntervalCount, Quantity: row.Quantity, RolloverCap: row.RolloverCap, Enabled: row.Enabled, Version: row.Version, CreatedAt: row.CreatedAt.Time, UpdatedAt: row.UpdatedAt.Time}
}
