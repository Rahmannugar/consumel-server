//go:build integration

package integration_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	repositories "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories"
	services "github.com/Rahmannugar/consumel-server/internal/core/consumption/services"
	"github.com/Rahmannugar/consumel-server/internal/infra/database/testdb"
)

func TestAllowanceBatchProtectionAndRecovery(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	f := createBalanceFixture(t, pool)
	ctx := t.Context()
	source := models.BalanceMutationSource{Type: models.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	repo := repositories.NewAllowancePlanRepository(pool)
	service := services.NewAllowancePlanService(repo)
	single := services.NewAllowanceService(repositories.NewAllowanceRepository(pool))
	anchor := time.Now().UTC().Truncate(time.Minute)
	var plan models.AllowancePlan
	for _, key := range []string{"other", "basic"} {
		p, err := service.Create(ctx, f.sandboxID, source, models.AllowancePlanCreateRequest{Key: key, Name: key, MeterKey: f.meterKey, Quantity: 120, IntervalUnit: "month", IntervalCount: 1, Enabled: true})
		if err != nil {
			t.Fatal(err)
		}
		plan = p
	}
	for _, id := range []string{"direct", "override", "other", "failing", "concurrent", "only_live"} {
		env := f.sandboxID
		if id == "only_live" {
			env = f.liveID
		}
		if _, err := pool.Exec(ctx, "INSERT INTO customers (id,project_environment_id,customer_id) VALUES (gen_random_uuid(),$1,$2)", env, id); err != nil {
			t.Fatal(err)
		}
	}
	for id, key := range map[string]string{"override": "basic", "other": "other"} {
		if _, err := single.Assign(ctx, f.sandboxID, id, f.meterKey, source, models.AllowanceSourceRequest{PlanKey: &key, StartsAt: anchor}); err != nil {
			t.Fatal(err)
		}
	}
	for id, v := range map[string]int64{"direct": 0, "override": 1} {
		if _, err := single.Save(ctx, f.sandboxID, id, f.meterKey, source, models.AllowanceRequest{StartsAt: anchor, Quantity: 70, Enabled: true, Version: v}); err != nil {
			t.Fatal(err)
		}
	}
	input := models.AllowanceBatchRequest{CustomerIDs: []string{f.customerID, "failing", "direct", "override", "other", "only_live"}, StartsAt: anchor, Version: plan.Version}
	invalid := input
	invalid.CustomerIDs = []string{f.customerID, " " + f.customerID}
	if _, err := service.AssignBatch(ctx, f.sandboxID, plan.Key, source, invalid); !errors.Is(err, models.ErrAllowancePlanInvalid) {
		t.Fatalf("duplicate IDs=%v", err)
	}
	if _, err := service.AssignBatch(ctx, f.liveID, plan.Key, source, input); !errors.Is(err, models.ErrAllowancePlanNotFound) {
		t.Fatalf("cross-environment=%v", err)
	}
	if _, err := pool.Exec(ctx, `CREATE FUNCTION fail_batch_item() RETURNS trigger LANGUAGE plpgsql AS $$
        BEGIN
            IF EXISTS (SELECT 1 FROM balances b JOIN customers c ON c.id=b.customer_id WHERE b.id=NEW.balance_id AND c.customer_id='failing') THEN
                RAISE EXCEPTION 'simulated database failure';
            END IF;
            RETURN NEW;
        END $$;
        CREATE TRIGGER fail_batch BEFORE INSERT ON recurring_allowances FOR EACH ROW EXECUTE FUNCTION fail_batch_item()`); err != nil {
		t.Fatal(err)
	}
	check := func(statuses ...string) {
		t.Helper()
		result, err := service.AssignBatch(ctx, f.sandboxID, plan.Key, source, input)
		if err != nil || len(result.Results) != len(statuses) {
			t.Fatalf("assign=%v,%v", result, err)
		}
		for i, row := range result.Results {
			if row.Status != statuses[i] || row.CustomerID != input.CustomerIDs[i] {
				t.Fatalf("row %d=%v, want %s", i, row, statuses[i])
			}
		}
	}
	check("assigned", "retryable", "protected", "protected", "protected", "not_found")
	if _, err := pool.Exec(ctx, "DROP TRIGGER fail_batch ON recurring_allowances"); err != nil {
		t.Fatal(err)
	}
	check("already_assigned", "assigned", "protected", "protected", "protected", "not_found")
	check("already_assigned", "already_assigned", "protected", "protected", "protected", "not_found")
	override, err := single.Get(ctx, f.sandboxID, "override", f.meterKey)
	if err != nil || override.Version != 2 || override.Pending == nil || override.Pending.SourceKind != "override" || override.Pending.Quantity != 70 {
		t.Fatalf("lost override=%v,%v", override, err)
	}

	input.CustomerIDs = []string{"concurrent"}
	var group sync.WaitGroup
	statuses := make(chan string, 6)
	for range cap(statuses) {
		group.Go(func() {
			res, e := service.AssignBatch(ctx, f.sandboxID, plan.Key, source, input)
			if e != nil || len(res.Results) != 1 {
				t.Errorf("concurrent batch=%v,%v", res, e)
				return
			}
			statuses <- res.Results[0].Status
		})
	}
	group.Wait()
	close(statuses)
	counts := map[string]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts["assigned"] != 1 || counts["already_assigned"] != 5 {
		t.Fatalf("concurrent result=%v", counts)
	}
	var periods, events int
	if err = pool.QueryRow(ctx, `SELECT count(*),(SELECT count(*) FROM outbox_events WHERE event_type='allowance.period.recorded.v1') FROM allowance_periods`).Scan(&periods, &events); err != nil || periods != 6 || events != 6 {
		t.Fatalf("periods=%d,events=%d,err=%v", periods, events, err)
	}

	// Simulate publication between preflight and acquiring the per-item lock.
	if _, err = service.Update(ctx, f.sandboxID, plan.Key, source, models.AllowancePlanUpdateRequest{Name: plan.Name, Quantity: 200, Enabled: true, Version: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.AssignIfAbsent(ctx, f.sandboxID, f.customerID, source, plan, anchor); !errors.Is(err, models.ErrAllowancePlanConflict) {
		t.Fatalf("missing under-lock version validation=%v", err)
	}
	if _, err = service.AssignBatch(ctx, f.sandboxID, plan.Key, source, input); !errors.Is(err, models.ErrAllowancePlanConflict) {
		t.Fatalf("missing preflight version validation=%v", err)
	}
}
