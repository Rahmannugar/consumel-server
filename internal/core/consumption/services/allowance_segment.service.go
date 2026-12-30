package services

import (
	"context"
	"strings"
	"unicode/utf8"

	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/google/uuid"
)

type SegmentRepository interface {
	Segments(context.Context, uuid.UUID, uuid.UUID, int) (models.SegmentPage, error)
	Members(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, int) (models.MemberPage, error)
	CreateSegment(context.Context, uuid.UUID, models.SegmentCreate) (models.Segment, error)
	ArchiveSegment(context.Context, uuid.UUID, uuid.UUID, int64) error
	ChangeMembership(context.Context, uuid.UUID, models.AllowancePlan, uuid.UUID, models.BalanceMutationSource, models.MembershipChange) (models.Segment, error)
}

func (s *AllowancePlanService) Segments(ctx context.Context, env uuid.UUID, key string, after uuid.UUID, limit int) (models.SegmentPage, error) {
	plan, err := s.Get(ctx, env, key)
	if err != nil {
		return models.SegmentPage{}, err
	}
	return s.repository.Segments(ctx, plan.ID, after, allowancePlanPageSize(limit))
}

func (s *AllowancePlanService) Members(ctx context.Context, env uuid.UUID, key string, id, after uuid.UUID, limit int) (models.MemberPage, error) {
	plan, err := s.Get(ctx, env, key)
	if err != nil {
		return models.MemberPage{}, err
	}
	return s.repository.Members(ctx, plan.ID, id, after, allowancePlanPageSize(limit))
}

func (s *AllowancePlanService) CreateSegment(ctx context.Context, env uuid.UUID, key string, in models.SegmentCreate) (models.Segment, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > 100 || strings.ContainsRune(in.Name, 0) || in.Version < 1 {
		return models.Segment{}, models.ErrSegmentInvalid
	}
	plan, err := s.Get(ctx, env, key)
	if err != nil {
		return models.Segment{}, err
	}
	return s.repository.CreateSegment(ctx, plan.ID, in)
}

func (s *AllowancePlanService) ArchiveSegment(ctx context.Context, env uuid.UUID, key string, id uuid.UUID, version int64) error {
	if version < 1 {
		return models.ErrSegmentInvalid
	}
	plan, err := s.Get(ctx, env, key)
	if err != nil {
		return err
	}
	return s.repository.ArchiveSegment(ctx, plan.ID, id, version)
}

func (s *AllowancePlanService) ChangeMembership(ctx context.Context, env uuid.UUID, key string, id uuid.UUID, source models.BalanceMutationSource, in models.MembershipChange) (models.Segment, error) {
	in.CustomerID = strings.TrimSpace(in.CustomerID)
	if in.Version < 1 || in.PlanVersion < 1 || !validAllowanceSource(source) || (in.Action != "join" && in.Action != "leave") || in.CustomerID == "" || utf8.RuneCountInString(in.CustomerID) > 255 || strings.ContainsRune(in.CustomerID, 0) {
		return models.Segment{}, models.ErrSegmentInvalid
	}
	plan, err := s.Get(ctx, env, key)
	if err != nil {
		return models.Segment{}, err
	}
	return s.repository.ChangeMembership(ctx, env, plan, id, source, in)
}
