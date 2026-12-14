package models

import (
	"errors"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrAllowancePlanInvalid  = errors.New("invalid allowance plan")
	ErrAllowancePlanNotFound = errors.New("allowance plan not found")
	ErrAllowancePlanConflict = errors.New("allowance plan version changed")
	ErrAllowancePlanInUse    = errors.New("allowance plan is in use")
	allowancePlanKeyPattern  = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
)

type AllowancePlanCreateRequest struct {
	Key           string `json:"key" validate:"required,max=64" pattern:"^[a-z][a-z0-9_-]{0,63}$" example:"basic"`
	Name          string `json:"name" validate:"required,max=100" example:"Basic allowance"`
	MeterKey      string `json:"meterKey" validate:"required,max=120" example:"api_calls"`
	IntervalUnit  string `json:"intervalUnit" validate:"required,oneof=minute hour day week month year" enums:"minute,hour,day,week,month,year" example:"month"`
	IntervalCount int32  `json:"intervalCount" validate:"required,min=1,max=1000000" example:"1"`
	Quantity      int64  `json:"quantity" validate:"required,min=1" example:"1000"`
	RolloverCap   int64  `json:"rolloverCap" validate:"min=0" example:"2000"`
	Enabled       bool   `json:"enabled" example:"true"`
}

func (r AllowancePlanCreateRequest) Validate() (AllowancePlanCreateRequest, error) {
	r.Name = strings.TrimSpace(r.Name)
	if !allowancePlanKeyPattern.MatchString(r.Key) || r.Name == "" || len(r.Name) > 100 || r.MeterKey == "" || len(r.MeterKey) > 120 || r.IntervalUnit == "" || r.IntervalCount < 1 {
		return r, ErrAllowancePlanInvalid
	}
	_, err := (AllowanceRequest{StartsAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), IntervalUnit: r.IntervalUnit, IntervalCount: r.IntervalCount, Quantity: r.Quantity, RolloverCap: r.RolloverCap, Enabled: r.Enabled}).Validate()
	if err != nil {
		return r, ErrAllowancePlanInvalid
	}
	return r, nil
}

type AllowancePlanUpdateRequest struct {
	Name        string `json:"name" validate:"required,max=100" example:"Basic allowance"`
	Quantity    int64  `json:"quantity" validate:"required,min=1" example:"1500"`
	RolloverCap int64  `json:"rolloverCap" validate:"min=0" example:"2000"`
	Enabled     bool   `json:"enabled" example:"true"`
	Version     int64  `json:"version" validate:"required,min=1" example:"1"`
}

func (r AllowancePlanUpdateRequest) Validate(key string) (AllowancePlanUpdateRequest, error) {
	validated, err := (AllowancePlanCreateRequest{Key: key, Name: r.Name, MeterKey: "validation", IntervalUnit: "month", IntervalCount: 1, Quantity: r.Quantity, RolloverCap: r.RolloverCap, Enabled: r.Enabled}).Validate()
	if err != nil || r.Version < 1 || r.Version == math.MaxInt64 {
		return r, ErrAllowancePlanInvalid
	}
	r.Name = validated.Name
	return r, nil
}
func (r AllowanceSourceRequest) Validate() error {
	if r.PlanKey != nil && !allowancePlanKeyPattern.MatchString(*r.PlanKey) {
		return ErrAllowancePlanInvalid
	}
	_, err := (AllowanceRequest{StartsAt: r.StartsAt, Version: r.Version, Quantity: 1, IntervalUnit: "month", IntervalCount: 1}).Validate()
	return err
}

type AllowancePlan struct {
	ID            uuid.UUID `json:"id"`
	Key           string    `json:"key"`
	Name          string    `json:"name"`
	MeterKey      string    `json:"meterKey"`
	IntervalUnit  string    `json:"intervalUnit"`
	IntervalCount int32     `json:"intervalCount"`
	Quantity      int64     `json:"quantity"`
	RolloverCap   int64     `json:"rolloverCap"`
	Enabled       bool      `json:"enabled"`
	Version       int64     `json:"version"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}
type AllowancePlans struct {
	Plans      []AllowancePlan `json:"plans"`
	NextCursor *string         `json:"nextCursor"`
}
type AllowanceAssignedPlan struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}
type AllowanceSourceRequest struct {
	PlanKey  *string   `json:"planKey" example:"basic"`
	StartsAt time.Time `json:"startsAt" validate:"required" format:"date-time" example:"2026-12-01T09:00:00Z"`
	Version  int64     `json:"version" validate:"min=0" example:"0"`
}

type AllowancePlanAssignment struct {
	CustomerID         string     `json:"customerId" validate:"required" example:"cust_northwind"`
	CustomerName       *string    `json:"customerName,omitempty" example:"Northwind Studio"`
	Retained           bool       `json:"retained" validate:"required" example:"true"`
	Current            bool       `json:"current" validate:"required" example:"false"`
	Pending            bool       `json:"pending" validate:"required" example:"true"`
	PendingEffectiveAt *time.Time `json:"pendingEffectiveAt,omitempty" format:"date-time" example:"2026-12-01T09:00:00Z"`
}

type AllowancePlanAssignments struct {
	Assignments []AllowancePlanAssignment `json:"assignments" validate:"required"`
	NextCursor  *string                   `json:"nextCursor,omitempty" example:"019a5db9-3e67-7000-8000-000000000002"`
}

type AllowancePlanRevision struct {
	Version     int64     `json:"version" validate:"required" example:"2"`
	Name        string    `json:"name" validate:"required" example:"Basic allowance"`
	Quantity    int64     `json:"quantity" validate:"required" example:"1500"`
	RolloverCap int64     `json:"rolloverCap" validate:"required" example:"2000"`
	Enabled     bool      `json:"enabled" validate:"required" example:"true"`
	SourceType  string    `json:"sourceType" validate:"required" enums:"dashboard_user,api_key" example:"dashboard_user"`
	SourceID    uuid.UUID `json:"sourceId" validate:"required" format:"uuid" example:"019a5db9-3e67-7000-8000-000000000002"`
	CreatedAt   time.Time `json:"createdAt" validate:"required" format:"date-time" example:"2026-12-01T09:00:00Z"`
}

type AllowancePlanRevisionPage struct {
	Revisions  []AllowancePlanRevision `json:"revisions" validate:"required"`
	NextCursor *string                 `json:"nextCursor,omitempty" example:"2"`
}
