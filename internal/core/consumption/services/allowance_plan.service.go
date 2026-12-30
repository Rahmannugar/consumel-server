package services

import (
	"context"
	"errors"
	"time"

	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/google/uuid"
)

type AllowancePlanRepository interface {
	SegmentRepository
	AssignIfAbsent(context.Context, uuid.UUID, string, models.BalanceMutationSource, models.AllowancePlan, time.Time) (string, error)
	Create(context.Context, uuid.UUID, models.BalanceMutationSource, models.AllowancePlanCreateRequest) (models.AllowancePlan, error)
	Update(context.Context, uuid.UUID, string, models.BalanceMutationSource, models.AllowancePlanUpdateRequest) (models.AllowancePlan, error)
	Get(context.Context, uuid.UUID, string) (models.AllowancePlan, error)
	List(context.Context, uuid.UUID, string, *models.OperationListCursor, int) (models.AllowancePlans, error)
	ListAssignments(context.Context, uuid.UUID, string, uuid.UUID, int) (models.AllowancePlanAssignments, error)
	ListRevisions(context.Context, uuid.UUID, string, int64, int) (models.AllowancePlanRevisionPage, error)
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
	return s.repository.List(ctx, env, meter, cursor, allowancePlanPageSize(limit))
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

func (s *AllowancePlanService) ListAssignments(ctx context.Context, env uuid.UUID, key string, after uuid.UUID, limit int) (models.AllowancePlanAssignments, error) {
	return s.repository.ListAssignments(ctx, env, key, after, allowancePlanPageSize(limit))
}

func (s *AllowancePlanService) ListRevisions(ctx context.Context, env uuid.UUID, key string, before int64, limit int) (models.AllowancePlanRevisionPage, error) {
	return s.repository.ListRevisions(ctx, env, key, before, allowancePlanPageSize(limit))
}

func allowancePlanPageSize(limit int) int {
	if limit <= 0 {
		return DefaultBalanceDetailPageSize
	}
	return min(limit, MaximumBalanceDetailPageSize)
}

// Validate the entire selection before writing. Each customer commits separately
// so a retry need only revisit unresolved entries, in the original input order.
func (s *AllowancePlanService) AssignBatch(ctx context.Context, env uuid.UUID, key string, source models.BalanceMutationSource, input models.AllowanceBatchRequest) (models.AllowanceBatchResult, error) {
	input, err := input.Validate(key)
	if err != nil || !validAllowanceSource(source) {
		return models.AllowanceBatchResult{}, models.ErrAllowancePlanInvalid
	}
	plan, err := s.repository.Get(ctx, env, key)
	if err != nil {
		return models.AllowanceBatchResult{}, err
	}
	if plan.Version != input.Version {
		return models.AllowanceBatchResult{}, models.ErrAllowancePlanConflict
	}
	schedule := models.AllowanceSchedule{Unit: plan.IntervalUnit, Count: plan.IntervalCount, Anchor: input.StartsAt}
	if _, _, _, err = schedule.Period(input.StartsAt); err != nil {
		return models.AllowanceBatchResult{}, models.ErrAllowancePlanInvalid
	}

	result := models.AllowanceBatchResult{Results: make([]models.AllowanceBatchItem, len(input.CustomerIDs))}
	for i, customer := range input.CustomerIDs {
		if err := ctx.Err(); err != nil {
			return models.AllowanceBatchResult{}, err
		}
		status, err := s.repository.AssignIfAbsent(ctx, env, customer, source, plan, input.StartsAt)
		switch {
		case errors.Is(err, models.ErrBalanceSubjectNotFound):
			status = "not_found"
		case errors.Is(err, models.ErrAllowancePlanNotFound), errors.Is(err, models.ErrAllowancePlanConflict), errors.Is(err, models.ErrAllowanceConflict), errors.Is(err, models.ErrBalanceOverflow):
			status = "conflict"
		case err != nil:
			status = "retryable"
		}
		result.Results[i] = models.AllowanceBatchItem{CustomerID: customer, Status: status}
	}
	return result, nil
}
