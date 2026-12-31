package services

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/google/uuid"
)

type ReconciliationRepository interface {
	Get(context.Context, uuid.UUID, uuid.UUID) (models.Reconciliation, error)
	Reconcile(context.Context, uuid.UUID, uuid.UUID, models.BalanceMutationSource, models.ReconciliationRequest) (models.Reconciliation, bool, error)
}
type ReconciliationService struct{ repository ReconciliationRepository }

func NewReconciliationService(repository ReconciliationRepository) *ReconciliationService {
	return &ReconciliationService{repository}
}
func (s *ReconciliationService) Get(ctx context.Context, env, event uuid.UUID) (models.Reconciliation, error) {
	if env == uuid.Nil || event == uuid.Nil {
		return models.Reconciliation{}, models.ErrReconciliationInvalid
	}
	return s.repository.Get(ctx, env, event)
}
func (s *ReconciliationService) Reconcile(ctx context.Context, env, event uuid.UUID, source models.BalanceMutationSource, input models.ReconciliationRequest) (models.Reconciliation, bool, error) {
	input.Reason = strings.TrimSpace(input.Reason)
	if env == uuid.Nil || event == uuid.Nil || !validAllowanceSource(source) || input.Reason == "" || !utf8.ValidString(input.Reason) || strings.ContainsRune(input.Reason, 0) || utf8.RuneCountInString(input.Reason) > 240 {
		return models.Reconciliation{}, false, models.ErrReconciliationInvalid
	}
	return s.repository.Reconcile(ctx, env, event, source, input)
}
