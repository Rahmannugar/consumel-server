package unit_test

import (
	"math"
	"testing"
	"time"

	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
)

func TestAllowancePlanValidationProtectsStableKeysAndUsableSchedules(t *testing.T) {
	valid := models.AllowancePlanCreateRequest{Key: "basic", Name: " Basic allowance ", MeterKey: "api_calls", IntervalUnit: "month", IntervalCount: 1, Quantity: 100, RolloverCap: 200, Enabled: true}
	normalized, err := valid.Validate()
	if err != nil || normalized.Name != "Basic allowance" {
		t.Fatalf("valid plan: %#v %v", normalized, err)
	}
	cases := map[string]func(*models.AllowancePlanCreateRequest){
		"missing_interval":       func(r *models.AllowancePlanCreateRequest) { r.IntervalUnit = ""; r.IntervalCount = 0 },
		"unusable_year_interval": func(r *models.AllowancePlanCreateRequest) { r.IntervalUnit = "year"; r.IntervalCount = 1000000 },
		"unstable_key":           func(r *models.AllowancePlanCreateRequest) { r.Key = "Basic" },
		"overflow":               func(r *models.AllowancePlanCreateRequest) { r.Quantity = math.MaxInt64; r.RolloverCap = 1 },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			r := valid
			change(&r)
			if _, err = r.Validate(); err == nil {
				t.Fatal("invalid plan accepted")
			}
		})
	}
}
func TestAllowanceSourceRequiresValidAnchorAndVersion(t *testing.T) {
	key := "basic"
	valid := models.AllowanceSourceRequest{PlanKey: &key, StartsAt: time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	detached := valid
	detached.PlanKey = nil
	if err := detached.Validate(); err != nil {
		t.Fatalf("explicit detach rejected: %v", err)
	}
	valid.StartsAt = valid.StartsAt.Add(time.Second)
	if err := valid.Validate(); err == nil {
		t.Fatal("subminute source anchor accepted")
	}
}
