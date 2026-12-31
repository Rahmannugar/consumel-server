package models

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrReconciliationInvalid  = errors.New("invalid reconciliation request")
	ErrReconciliationNotFound = errors.New("usage event not found")
	ErrReconciliationDenied   = errors.New("denied usage cannot be reconciled")
	ErrReconciliationConflict = errors.New("event already reconciled with a different reason")
	ErrReconciliationReview   = errors.New("reconciliation requires review")
)

type ReconciliationRequest struct {
	Reason string `json:"reason" validate:"required,min=1,max=240" example:"Export failed after authorization"`
}

type Reconciliation struct {
	EventID          uuid.UUID  `json:"eventId" format:"uuid" example:"019ab023-1e98-74de-b498-8fae0a9925e7"`
	Status           string     `json:"status" enums:"eligible,reconciled,review_required" example:"reconciled"`
	Quantity         int64      `json:"quantity" example:"10"`
	RestoredQuantity int64      `json:"restoredQuantity" example:"6"`
	ExpiredQuantity  int64      `json:"expiredQuantity" example:"1"`
	UnfundedQuantity int64      `json:"unfundedQuantity" example:"3"`
	ReviewCode       *string    `json:"reviewCode" enums:"allocation_missing,balance_reset,overflow"`
	Reason           *string    `json:"reason" example:"Export failed after authorization"`
	SourceType       *string    `json:"sourceType" enums:"api_key,dashboard_user" example:"dashboard_user"`
	SourceID         *uuid.UUID `json:"sourceId" format:"uuid" example:"019ab023-1e98-74de-b498-8fae0a9925e8"`
	ReconciledAt     *time.Time `json:"reconciledAt" format:"date-time" example:"2026-09-30T12:15:00Z"`
}
