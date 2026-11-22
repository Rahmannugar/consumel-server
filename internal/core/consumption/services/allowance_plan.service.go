package services

import (
	"context"
	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/google/uuid"
)

type AllowancePlanRepository interface {
	Create(context.Context, uuid.UUID, models.BalanceMutationSource, models.AllowancePlanCreateRequest) (models.AllowancePlan, error)
	Update(context.Context, uuid.UUID, string, models.BalanceMutationSource, models.AllowancePlanUpdateRequest) (models.AllowancePlan, error)
	Get(context.Context, uuid.UUID, string) (models.AllowancePlan, error)
	List(context.Context, uuid.UUID, string, *models.OperationListCursor, int) (models.AllowancePlans, error)
	Archive(context.Context, uuid.UUID, string, int64) error
}
type AllowancePlanService struct{ repository AllowancePlanRepository }

func NewAllowancePlanService(r AllowancePlanRepository) *AllowancePlanService {
	return &AllowancePlanService{repository: r}
}
func (s *AllowancePlanService) Create(ctx context.Context, env uuid.UUID, source models.BalanceMutationSource, input models.AllowancePlanCreateRequest) (models.AllowancePlan, error) {
	input, err := input.Validate()
	if err != nil {
		return models.AllowancePlan{}, err
	}
	if !validAllowanceSource(source) {
		return models.AllowancePlan{}, models.ErrAllowancePlanInvalid
	}
	return s.repository.Create(ctx, env, source, input)
}
func (s *AllowancePlanService) Update(ctx context.Context, env uuid.UUID, key string, source models.BalanceMutationSource, input models.AllowancePlanUpdateRequest) (models.AllowancePlan, error) {
	input, err := input.Validate(key)
	if err != nil {
		return models.AllowancePlan{}, err
	}
	if !validAllowanceSource(source) {
		return models.AllowancePlan{}, models.ErrAllowancePlanInvalid
	}
	return s.repository.Update(ctx, env, key, source, input)
}
func (s *AllowancePlanService) Get(ctx context.Context, env uuid.UUID, key string) (models.AllowancePlan, error) {
	return s.repository.Get(ctx, env, key)
}
func (s *AllowancePlanService) List(ctx context.Context, env uuid.UUID, meter string, cursor *models.OperationListCursor, limit int) (models.AllowancePlans, error) {
	if limit <= 0 {
		limit = DefaultBalanceDetailPageSize
	}
	if limit > MaximumBalanceDetailPageSize {
		limit = MaximumBalanceDetailPageSize
	}
	return s.repository.List(ctx, env, meter, cursor, limit)
}
func (s *AllowancePlanService) Archive(ctx context.Context, env uuid.UUID, key string, version int64) error {
	if version < 1 {
		return models.ErrAllowancePlanInvalid
	}
	return s.repository.Archive(ctx, env, key, version)
}

func validAllowanceSource(source models.BalanceMutationSource) bool {
	return source.ActorID != uuid.Nil && (source.Type == models.BalanceSourceAPIKey || source.Type == models.BalanceSourceDashboardUser)
}
