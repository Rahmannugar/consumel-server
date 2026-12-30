package models

import (
	"errors"

	"github.com/google/uuid"
)

var (
	ErrSegmentInvalid  = errors.New("invalid allowance segment")
	ErrSegmentConflict = errors.New("segment changed or customer has an existing policy")
	ErrSegmentMissing  = errors.New("segment or member unavailable")
)

type SegmentCreate struct {
	Name    string `json:"name" validate:"required,max=100" example:"Early access"`
	Version int64  `json:"version" validate:"required,min=1" example:"2"`
}

type MembershipChange struct {
	CustomerID  string `json:"customerId" validate:"required,max=255" example:"cust_northwind"`
	Action      string `json:"action" validate:"required,oneof=join leave" enums:"join,leave" example:"join"`
	Version     int64  `json:"version" validate:"required,min=1" example:"1"`
	PlanVersion int64  `json:"planVersion" validate:"required,min=1" example:"2"`
}

type Segment struct {
	ID          uuid.UUID `json:"id" validate:"required" format:"uuid" example:"019a5db9-3e67-7000-8000-000000000009"`
	Name        string    `json:"name" validate:"required" example:"Early access"`
	Version     int64     `json:"version" validate:"required" example:"3"`
	MemberCount int64     `json:"memberCount" example:"2"`
}

type SegmentPage struct {
	Segments   []Segment `json:"segments" validate:"required"`
	NextCursor *string   `json:"nextCursor" example:"019a5db9-3e67-7000-8000-000000000009"`
}

type SegmentMember struct {
	CustomerID string `json:"customerId" validate:"required" example:"cust_northwind"`
	Managed    bool   `json:"managed" example:"true"`
}

type MemberPage struct {
	Members    []SegmentMember `json:"members" validate:"required"`
	NextCursor *string         `json:"nextCursor" example:"019a5db9-3e67-7000-8000-000000000011"`
}
