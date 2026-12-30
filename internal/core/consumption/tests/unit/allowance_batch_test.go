package unit_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
)

func TestBatchRejectsAmbiguousAssignmentsBeforeWriting(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, ids := range [][]string{nil, {" "}, {"one", " one "}, {"two\x00"}, {strings.Repeat("a", 256)}, make([]string, 51)} {
		input := models.AllowanceBatchRequest{CustomerIDs: ids, StartsAt: now, Version: 1}
		if _, err := input.Validate("gold"); err == nil {
			t.Errorf("accepted invalid selection %q", ids)
		}
	}
	for _, at := range []time.Time{now.Add(time.Second), now.In(time.FixedZone("offset", 3600)), {}} {
		input := models.AllowanceBatchRequest{CustomerIDs: []string{"one"}, StartsAt: at, Version: 1}
		if _, err := input.Validate("gold"); err == nil {
			t.Errorf("accepted ambiguous anchor %v", at)
		}
	}
}
