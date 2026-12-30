package models

import (
	"strings"
	"time"
	"unicode/utf8"

	customermodels "github.com/Rahmannugar/consumel-server/internal/customers/models"
)

type AllowanceBatchRequest struct {
	CustomerIDs []string  `json:"customerIds" validate:"required,min=1,max=50,unique,dive,required,max=255" example:"cust_northwind,cust_lakeside"`
	StartsAt    time.Time `json:"startsAt" validate:"required" format:"date-time" example:"2026-12-01T09:00:00Z"`
	Version     int64     `json:"version" validate:"required,min=1" format:"int64" example:"2"`
}

func (r AllowanceBatchRequest) Validate(key string) (AllowanceBatchRequest, error) {
	_, offset := r.StartsAt.Zone()
	if offset != 0 || r.Version < 1 || len(r.CustomerIDs) == 0 || len(r.CustomerIDs) > 50 ||
		(AllowanceSourceRequest{PlanKey: &key, StartsAt: r.StartsAt}).Validate() != nil {
		return r, ErrAllowancePlanInvalid
	}
	normalized := make([]string, len(r.CustomerIDs))
	seen := make(map[string]bool, len(r.CustomerIDs))
	for i, raw := range r.CustomerIDs {
		id := strings.TrimSpace(raw)
		if id == "" || strings.ContainsRune(id, 0) || !utf8.ValidString(id) || utf8.RuneCountInString(id) > customermodels.MaximumCustomerIDLength || seen[id] {
			return r, ErrAllowancePlanInvalid
		}
		normalized[i] = id
		seen[id] = true
	}
	r.CustomerIDs = normalized
	r.StartsAt = r.StartsAt.UTC()
	return r, nil
}

type AllowanceBatchResult struct {
	Results []AllowanceBatchItem `json:"results" validate:"required"`
}

type AllowanceBatchItem struct {
	CustomerID string `json:"customerId" validate:"required" example:"cust_northwind"`
	Status     string `json:"status" validate:"required" enums:"assigned,already_assigned,protected,not_found,conflict,retryable" example:"assigned"`
}
