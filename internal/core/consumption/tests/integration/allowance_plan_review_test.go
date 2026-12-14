//go:build integration

package integration_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	consumptionmodels "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	consumptionrepositories "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories"
	consumptiondb "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories/generated"
	consumptionservices "github.com/Rahmannugar/consumel-server/internal/core/consumption/services"
	"github.com/Rahmannugar/consumel-server/internal/infra/database/testdb"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// These cases use recorded revision times to model a worker outage without
// sleeping through real months. Every assertion exercises the real database
// transaction used by both request recovery and worker renewal.
func TestAllowancePlanReviewHistoricalRecovery(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		name := "changing_quantities"
		if disabled {
			name = "disable_resets_carry"
		}
		t.Run(name, func(t *testing.T) {
			pool := testdb.OpenMigratedDatabase(t)
			f := createBalanceFixture(t, pool)
			plans := consumptionrepositories.NewAllowancePlanRepository(pool)
			allowances := consumptionrepositories.NewAllowanceRepository(pool)
			source := consumptionmodels.BalanceMutationSource{Type: consumptionmodels.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
			anchor := time.Date(time.Now().UTC().Year(), time.Now().UTC().Month()-6, 1, 0, 0, 0, 0, time.UTC)
			plan, err := plans.Create(t.Context(), f.sandboxID, source, consumptionmodels.AllowancePlanCreateRequest{
				Key: "historical", Name: "Historical allowance", MeterKey: f.meterKey,
				IntervalUnit: "month", IntervalCount: 1, Quantity: 100, RolloverCap: 1000, Enabled: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			key := plan.Key
			policy, err := allowances.Assign(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{PlanKey: &key, StartsAt: anchor})
			if err != nil {
				t.Fatal(err)
			}
			plan, err = plans.Update(t.Context(), f.sandboxID, key, source, consumptionmodels.AllowancePlanUpdateRequest{Name: plan.Name, Quantity: 200, RolloverCap: 1000, Enabled: !disabled, Version: plan.Version})
			if err != nil {
				t.Fatal(err)
			}
			plan, err = plans.Update(t.Context(), f.sandboxID, key, source, consumptionmodels.AllowancePlanUpdateRequest{Name: plan.Name, Quantity: 300, RolloverCap: 1000, Enabled: true, Version: plan.Version})
			if err != nil {
				t.Fatal(err)
			}
			current, _, index := consumptionmodels.AllowancePeriod(anchor, time.Now().UTC())
			oldStart := consumptionmodels.MonthBoundary(anchor, index-3)
			// The first edit takes effect two renewals before the present, the
			// second one renewal before it. A disabled middle segment must erase
			// the earlier carry before credits become enabled again.
			if _, err = pool.Exec(t.Context(), `UPDATE allowance_plan_revisions SET created_at=CASE version WHEN 1 THEN $2::timestamptz WHEN 2 THEN $3::timestamptz ELSE $4::timestamptz END WHERE plan_id=$1`, plan.ID, anchor, oldStart.Add(24*time.Hour), consumptionmodels.MonthBoundary(anchor, index-2).Add(24*time.Hour)); err != nil {
				t.Fatal(err)
			}
			moveAllowanceIntoPast(t, pool, policy.ID, anchor, 3)
			id := reviewAllowanceBalanceID(t, pool, policy.ID)
			if err = allowances.Renew(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			balances := consumptionservices.NewBalanceService(consumptionrepositories.NewBalanceRepository(pool))
			balance, err := balances.Get(t.Context(), f.sandboxID, f.customerID, f.meterKey)
			want := int64(900) // 100 old + 200 missed + 300 missed + 300 current.
			if disabled {
				want = 600 // Disabled first missed period erases 100; next two grant 300.
			}
			if err != nil || balance.Quantity != want {
				t.Fatalf("balance=%#v, error=%v; want %d", balance, err, want)
			}
			var quantity, carry, version int64
			if err = pool.QueryRow(t.Context(), `SELECT quantity,carried_quantity,plan_version FROM allowance_periods WHERE allowance_id=$1 AND period_start=$2`, policy.ID, current).Scan(&quantity, &carry, &version); err != nil {
				t.Fatal(err)
			}
			if quantity != want || carry != want-300 || version != 3 {
				t.Fatalf("recorded quantity=%d, carry=%d, version=%d", quantity, carry, version)
			}
			// A second renewal is a retry, not another issuance.
			if err = allowances.Renew(t.Context(), id); err != nil {
				t.Fatal(err)
			}
			var periods int
			if err = pool.QueryRow(t.Context(), `SELECT count(*) FROM allowance_periods WHERE allowance_id=$1`, policy.ID).Scan(&periods); err != nil || periods != 2 {
				t.Fatalf("period count=%d, error=%v", periods, err)
			}
		})
	}
}

func reviewAllowanceBalanceID(t *testing.T, pool *pgxpool.Pool, policyID uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := pool.QueryRow(t.Context(), `SELECT balance_id FROM recurring_allowances WHERE id=$1`, policyID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAllowancePlanReviewArchiveAndEnvironmentIsolation(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	f := createBalanceFixture(t, pool)
	plans := consumptionrepositories.NewAllowancePlanRepository(pool)
	allowances := consumptionrepositories.NewAllowanceRepository(pool)
	source := consumptionmodels.BalanceMutationSource{Type: consumptionmodels.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	plan, err := plans.Create(t.Context(), f.sandboxID, source, consumptionmodels.AllowancePlanCreateRequest{Key: "shared", Name: "Shared allowance", MeterKey: f.meterKey, IntervalUnit: "month", IntervalCount: 1, Quantity: 100, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = plans.Get(t.Context(), f.liveID, plan.Key); !errors.Is(err, consumptionmodels.ErrAllowancePlanNotFound) {
		t.Fatalf("cross-environment lookup=%v", err)
	}
	plan, err = plans.Update(t.Context(), f.sandboxID, plan.Key, source, consumptionmodels.AllowancePlanUpdateRequest{Name: plan.Name, Quantity: 150, Enabled: true, Version: plan.Version})
	if err != nil {
		t.Fatal(err)
	}
	key := plan.Key
	if _, err = plans.ListRevisions(t.Context(), f.liveID, key, 0, 20); !errors.Is(err, consumptionmodels.ErrAllowancePlanNotFound) {
		t.Fatalf("cross-environment revision history=%v", err)
	}
	if _, err = plans.ListAssignments(t.Context(), f.liveID, key, uuid.Nil, 20); !errors.Is(err, consumptionmodels.ErrAllowancePlanNotFound) {
		t.Fatalf("cross-environment assignments=%v", err)
	}
	anchor := time.Now().UTC().Truncate(time.Minute)
	if _, err = allowances.Assign(t.Context(), f.liveID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{PlanKey: &key, StartsAt: anchor}); !errors.Is(err, consumptionmodels.ErrAllowancePlanNotFound) {
		t.Fatalf("cross-environment assignment=%v", err)
	}
	policy, err := allowances.Assign(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{PlanKey: &key, StartsAt: anchor})
	if err != nil {
		t.Fatal(err)
	}
	if policy.Current == nil || policy.Current.Quantity != 150 || policy.Current.PlanVersion == nil || *policy.Current.PlanVersion != 2 {
		t.Fatalf("initial assignment did not use chosen current plan revision: %#v", policy)
	}
	if err = plans.Archive(t.Context(), f.sandboxID, key, plan.Version); !errors.Is(err, consumptionmodels.ErrAllowancePlanInUse) {
		t.Fatalf("archive assigned plan=%v", err)
	}
	current := reviewPlanAssignment(t, plans, f, key)
	if !current.Retained || !current.Current || current.Pending || current.PendingEffectiveAt != nil {
		t.Fatalf("current inheritance=%#v", current)
	}

	// A customer override must remain restorable to its selected plan, so the
	// former binding still protects the plan from archival.
	policy, err = allowances.Save(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceRequest{StartsAt: anchor, Quantity: 250, Enabled: true, Version: policy.Version, IntervalUnit: "month", IntervalCount: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = plans.Archive(t.Context(), f.sandboxID, key, plan.Version); !errors.Is(err, consumptionmodels.ErrAllowancePlanInUse) {
		t.Fatalf("archive overridden selected plan=%v", err)
	}
	// Make the override effective and schedule restoration at the next renewal.
	if _, err = pool.Exec(t.Context(), "UPDATE allowance_revisions SET effective_at=$2 WHERE allowance_id=$1 AND version=$3", policy.ID, anchor, policy.Version); err != nil {
		t.Fatal(err)
	}
	retained := reviewPlanAssignment(t, plans, f, key)
	if !retained.Retained || retained.Current || retained.Pending {
		t.Fatalf("override retained association=%#v", retained)
	}
	policy, err = allowances.Assign(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{PlanKey: &key, StartsAt: anchor, Version: policy.Version})
	if err != nil {
		t.Fatal(err)
	}
	pending := reviewPlanAssignment(t, plans, f, key)
	if !pending.Retained || pending.Current || !pending.Pending || pending.PendingEffectiveAt == nil || !pending.PendingEffectiveAt.After(anchor) {
		t.Fatalf("pending inheritance=%#v", pending)
	}
	policy, err = allowances.Save(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceRequest{StartsAt: anchor, Quantity: 250, Enabled: true, Version: policy.Version, IntervalUnit: "month", IntervalCount: 1})
	if err != nil {
		t.Fatal(err)
	}
	policy, err = allowances.Assign(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{StartsAt: anchor, Version: policy.Version})
	if err != nil {
		t.Fatal(err)
	}
	moveAllowanceIntoPast(t, pool, policy.ID, anchor, 1)
	if _, err = pool.Exec(t.Context(), "UPDATE allowance_revisions SET effective_at=$2 WHERE allowance_id=$1 AND version>1", policy.ID, anchor); err != nil {
		t.Fatal(err)
	}
	if err = allowances.Renew(t.Context(), reviewAllowanceBalanceID(t, pool, policy.ID)); err != nil {
		t.Fatal(err)
	}
	assignments, err := plans.ListAssignments(t.Context(), f.sandboxID, key, uuid.Nil, 20)
	if err != nil || assignments.Assignments == nil || len(assignments.Assignments) != 0 || assignments.NextCursor != nil {
		t.Fatalf("historical association was included: %#v, %v", assignments, err)
	}
	if err = plans.Archive(t.Context(), f.sandboxID, key, plan.Version); err != nil {
		t.Fatalf("archive detached historical plan: %v", err)
	}
	// Historical references must not make active direct policies unavailable
	// after their formerly selected plan is archived.
	loaded, err := allowances.Get(t.Context(), f.sandboxID, f.customerID, f.meterKey)
	if err != nil || loaded.Current == nil || loaded.Current.Quantity != 250 || loaded.AssignedPlan != nil {
		t.Fatalf("get after former plan archived=%#v,error=%v", loaded, err)
	}
	if _, err = plans.Get(t.Context(), f.sandboxID, key); !errors.Is(err, consumptionmodels.ErrAllowancePlanNotFound) {
		t.Fatalf("archived plan remained visible: %v", err)
	}
	latest, err := plans.ListRevisions(t.Context(), f.sandboxID, key, 0, 1)
	if err != nil || len(latest.Revisions) != 1 || latest.Revisions[0].Version != 2 || latest.Revisions[0].Quantity != 150 || latest.Revisions[0].SourceID != source.ActorID || latest.NextCursor == nil || *latest.NextCursor != "2" {
		t.Fatalf("archived revision head=%#v, %v", latest, err)
	}
	oldest, err := plans.ListRevisions(t.Context(), f.sandboxID, key, 2, 1)
	if err != nil || len(oldest.Revisions) != 1 || oldest.Revisions[0].Version != 1 || oldest.Revisions[0].Quantity != 100 || oldest.NextCursor != nil {
		t.Fatalf("archived revision tail=%#v, %v", oldest, err)
	}
}

func reviewPlanAssignment(t *testing.T, plans *consumptionrepositories.AllowancePlanRepository, f balanceFixture, key string) consumptionmodels.AllowancePlanAssignment {
	t.Helper()
	page, err := plans.ListAssignments(t.Context(), f.sandboxID, key, uuid.Nil, 1)
	if err != nil || len(page.Assignments) != 1 || page.Assignments[0].CustomerID != f.customerID || page.NextCursor != nil {
		t.Fatalf("plan assignments=%#v, %v", page, err)
	}
	return page.Assignments[0]
}

func TestAllowancePlanReviewWaitingEditorDoesNotBackdateRevision(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	f := createBalanceFixture(t, pool)
	plans := consumptionrepositories.NewAllowancePlanRepository(pool)
	source := consumptionmodels.BalanceMutationSource{Type: consumptionmodels.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	plan, err := plans.Create(t.Context(), f.sandboxID, source, consumptionmodels.AllowancePlanCreateRequest{Key: "waiting", Name: "Waiting editor", MeterKey: f.meterKey, IntervalUnit: "month", IntervalCount: 1, Quantity: 100, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(t.Context(), "SELECT id FROM allowance_plans WHERE id=$1 FOR SHARE", plan.ID); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		_, updateErr := plans.Update(t.Context(), f.sandboxID, plan.Key, source, consumptionmodels.AllowancePlanUpdateRequest{Name: plan.Name, Quantity: 200, Enabled: true, Version: plan.Version})
		finished <- updateErr
	}()
	// Observe a real PostgreSQL lock waiter rather than assuming the goroutine
	// has opened its transaction after an arbitrary sleep.
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting bool
		err = pool.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%FROM allowance_plans%' AND cardinality(pg_blocking_pids(pid)) > 0)`).Scan(&waiting)
		if err != nil {
			t.Fatal(err)
		}
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("plan editor did not wait on the shared plan lock")
		}
		time.Sleep(5 * time.Millisecond)
	}
	var beforeRelease time.Time
	if err = tx.QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&beforeRelease); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = <-finished; err != nil {
		t.Fatal(err)
	}
	var published time.Time
	if err = pool.QueryRow(t.Context(), "SELECT created_at FROM allowance_plan_revisions WHERE plan_id=$1 AND version=2", plan.ID).Scan(&published); err != nil {
		t.Fatal(err)
	}
	if published.Before(beforeRelease) {
		t.Fatalf("waiting edit published at %s before lock release %s", published, beforeRelease)
	}
}

func TestAllowancePlanReviewConcurrentArchiveCannotAcceptAssignment(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	f := createBalanceFixture(t, pool)
	plans := consumptionrepositories.NewAllowancePlanRepository(pool)
	allowances := consumptionrepositories.NewAllowanceRepository(pool)
	source := consumptionmodels.BalanceMutationSource{Type: consumptionmodels.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	plan, err := plans.Create(t.Context(), f.sandboxID, source, consumptionmodels.AllowancePlanCreateRequest{Key: "racing", Name: "Racing archive", MeterKey: f.meterKey, IntervalUnit: "month", IntervalCount: 1, Quantity: 100, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err = tx.Exec(t.Context(), "SELECT id FROM allowance_plans WHERE id=$1 FOR UPDATE", plan.ID); err != nil {
		t.Fatal(err)
	}
	assigned := make(chan error, 1)
	archived := make(chan error, 1)
	key := plan.Key
	anchor := time.Now().UTC().Truncate(time.Minute)
	go func() {
		_, e := allowances.Assign(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{PlanKey: &key, StartsAt: anchor})
		assigned <- e
	}()
	go func() { archived <- plans.Archive(t.Context(), f.sandboxID, key, plan.Version) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiters int
		if err = pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock' AND query LIKE '%FROM allowance_plans%'`).Scan(&waiters); err != nil {
			t.Fatal(err)
		}
		if waiters >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("archive and assignment did not both wait on the plan lock")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err = tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	assignmentErr, archiveErr := <-assigned, <-archived
	switch {
	case assignmentErr == nil:
		if !errors.Is(archiveErr, consumptionmodels.ErrAllowancePlanInUse) {
			t.Fatalf("assignment succeeded while archive returned %v", archiveErr)
		}
	case archiveErr == nil:
		if !errors.Is(assignmentErr, consumptionmodels.ErrAllowancePlanNotFound) {
			t.Fatalf("archive succeeded while assignment returned %v", assignmentErr)
		}
	default:
		t.Fatalf("neither operation completed: assignment=%v,archive=%v", assignmentErr, archiveErr)
	}
	var invalid int
	if err = pool.QueryRow(t.Context(), `SELECT count(*) FROM recurring_allowances a JOIN allowance_plans p ON p.id=a.assigned_plan_id WHERE p.archived_at IS NOT NULL`).Scan(&invalid); err != nil || invalid != 0 {
		t.Fatalf("archived bound plans=%d,error=%v", invalid, err)
	}
}

func TestAllowancePlanReviewRenewalRollsBackAndSerializesWithConsume(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	f := createBalanceFixture(t, pool)
	plans := consumptionrepositories.NewAllowancePlanRepository(pool)
	allowances := consumptionrepositories.NewAllowanceRepository(pool)
	source := consumptionmodels.BalanceMutationSource{Type: consumptionmodels.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	anchor := time.Date(time.Now().UTC().Year(), time.Now().UTC().Month()-6, 1, 0, 0, 0, 0, time.UTC)
	plan, err := plans.Create(t.Context(), f.sandboxID, source, consumptionmodels.AllowancePlanCreateRequest{Key: "atomic", Name: "Atomic allowance", MeterKey: f.meterKey, IntervalUnit: "month", IntervalCount: 1, Quantity: 100, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	key := plan.Key
	policy, err := allowances.Assign(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{PlanKey: &key, StartsAt: anchor})
	if err != nil {
		t.Fatal(err)
	}
	plan, err = plans.Update(t.Context(), f.sandboxID, key, source, consumptionmodels.AllowancePlanUpdateRequest{Name: plan.Name, Quantity: 200, Enabled: true, Version: plan.Version})
	if err != nil {
		t.Fatal(err)
	}
	start, _, _ := consumptionmodels.AllowancePeriod(anchor, time.Now().UTC())
	if _, err = pool.Exec(t.Context(), "UPDATE allowance_plan_revisions SET created_at=$2 WHERE plan_id=$1 AND version=2", plan.ID, start.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	moveAllowanceIntoPast(t, pool, policy.ID, anchor, 1)
	id := reviewAllowanceBalanceID(t, pool, policy.ID)
	if _, err = pool.Exec(t.Context(), `CREATE FUNCTION review_reject_plan_event() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.event_type='allowance.period.recorded.v1' THEN RAISE EXCEPTION 'injected outbox failure'; END IF; RETURN NEW; END $$; CREATE TRIGGER review_reject_plan BEFORE INSERT ON outbox_events FOR EACH ROW EXECUTE FUNCTION review_reject_plan_event()`); err != nil {
		t.Fatal(err)
	}
	if err = allowances.Renew(t.Context(), id); err == nil {
		t.Fatal("renewal accepted injected outbox failure")
	}
	var periods, grants int
	var due time.Time
	if err = pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM allowance_periods WHERE allowance_id=$1),(SELECT count(*) FROM entitlement_grants WHERE balance_id=$2),next_period_at FROM recurring_allowances WHERE id=$1`, policy.ID, id).Scan(&periods, &grants, &due); err != nil {
		t.Fatal(err)
	}
	if periods != 1 || grants != 1 || !due.Equal(start) {
		t.Fatalf("partial renewal committed: periods=%d,grants=%d,due=%s", periods, grants, due)
	}
	if _, err = pool.Exec(t.Context(), "DROP TRIGGER review_reject_plan ON outbox_events"); err != nil {
		t.Fatal(err)
	}
	consume := consumptionservices.NewConsumeService(consumptionrepositories.NewConsumeRepository(pool))
	results := make(chan error, 8)
	var group sync.WaitGroup
	for i := range 8 {
		group.Add(1)
		requestKey := newV7(t)
		go func() {
			defer group.Done()
			if i%2 == 0 {
				results <- allowances.Renew(t.Context(), id)
			} else {
				_, _, e := consume.Consume(t.Context(), f.sandboxID, uuid.Nil, requestKey.String(), consumptionmodels.ConsumeRequest{CustomerID: f.customerID, MeterKey: f.meterKey, Quantity: 1})
				results <- e
			}
		}()
	}
	group.Wait()
	close(results)
	for e := range results {
		if e != nil {
			t.Fatal(e)
		}
	}
	balances := consumptionservices.NewBalanceService(consumptionrepositories.NewBalanceRepository(pool))
	balance, err := balances.Get(t.Context(), f.sandboxID, f.customerID, f.meterKey)
	if err != nil || balance.Quantity != 196 {
		t.Fatalf("competing renewal/consume balance=%#v,error=%v", balance, err)
	}
	var version int64
	if err = pool.QueryRow(t.Context(), "SELECT count(*),max(plan_version) FROM allowance_periods WHERE allowance_id=$1", policy.ID).Scan(&periods, &version); err != nil || periods != 2 || version != 2 {
		t.Fatalf("periods=%d,version=%d,error=%v", periods, version, err)
	}
}

func TestAllowancePlanReviewFutureStartUsesLatestPlanRevision(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	f := createBalanceFixture(t, pool)
	plans := consumptionrepositories.NewAllowancePlanRepository(pool)
	allowances := consumptionrepositories.NewAllowanceRepository(pool)
	source := consumptionmodels.BalanceMutationSource{Type: consumptionmodels.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	plan, err := plans.Create(t.Context(), f.sandboxID, source, consumptionmodels.AllowancePlanCreateRequest{Key: "future", Name: "Future allowance", MeterKey: f.meterKey, IntervalUnit: "month", IntervalCount: 1, Quantity: 100, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	key := plan.Key
	startsAt := time.Now().UTC().Truncate(time.Minute).Add(24 * time.Hour)
	policy, err := allowances.Assign(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{PlanKey: &key, StartsAt: startsAt})
	if err != nil || policy.Current != nil || policy.Pending == nil {
		t.Fatalf("future assignment=%#v,error=%v", policy, err)
	}
	plan, err = plans.Update(t.Context(), f.sandboxID, key, source, consumptionmodels.AllowancePlanUpdateRequest{Name: plan.Name, Quantity: 250, Enabled: true, Version: plan.Version})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := allowances.Get(t.Context(), f.sandboxID, f.customerID, f.meterKey)
	if err != nil || loaded.Current != nil || loaded.Pending == nil {
		t.Fatalf("future assignment after plan edit=%#v,error=%v", loaded, err)
	}
	if loaded.Pending.Quantity != 250 || loaded.Pending.PlanVersion == nil || *loaded.Pending.PlanVersion != plan.Version || !loaded.Pending.EffectiveAt.Equal(startsAt) {
		t.Fatalf("future assignment did not reflect latest plan at its start: %#v", loaded.Pending)
	}
	var periods int
	if err = pool.QueryRow(t.Context(), "SELECT count(*) FROM allowance_periods WHERE allowance_id=$1", policy.ID).Scan(&periods); err != nil || periods != 0 {
		t.Fatalf("future assignment issued early: periods=%d,error=%v", periods, err)
	}
}

func TestAllowancePlanReviewTrimsHistoryWithoutChangingCurrentOrPending(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	f := createBalanceFixture(t, pool)
	plans := consumptionrepositories.NewAllowancePlanRepository(pool)
	allowances := consumptionrepositories.NewAllowanceRepository(pool)
	source := consumptionmodels.BalanceMutationSource{Type: consumptionmodels.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	anchor := time.Date(time.Now().UTC().Year(), time.Now().UTC().Month()-6, 1, 0, 0, 0, 0, time.UTC)
	plan, err := plans.Create(t.Context(), f.sandboxID, source, consumptionmodels.AllowancePlanCreateRequest{Key: "history", Name: "History allowance", MeterKey: f.meterKey, IntervalUnit: "month", IntervalCount: 1, Quantity: 100, RolloverCap: 1000, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	key := plan.Key
	policy, err := allowances.Assign(t.Context(), f.sandboxID, f.customerID, f.meterKey, source, consumptionmodels.AllowanceSourceRequest{PlanKey: &key, StartsAt: anchor})
	if err != nil {
		t.Fatal(err)
	}
	for version := int64(2); version <= 11; version++ {
		quantity := 100 + version
		if version == 10 {
			quantity = 200
		}
		if version == 11 {
			quantity = 300
		}
		plan, err = plans.Update(t.Context(), f.sandboxID, key, source, consumptionmodels.AllowancePlanUpdateRequest{Name: plan.Name, Quantity: quantity, RolloverCap: 1000, Enabled: true, Version: plan.Version})
		if err != nil {
			t.Fatal(err)
		}
	}
	current, _, index := consumptionmodels.AllowancePeriod(anchor, time.Now().UTC())
	previous := consumptionmodels.MonthBoundary(anchor, index-1)
	// Preserve audit rows, but place publications in their historical periods.
	// Only the old assignment baseline, current predecessor, and pending edit
	// should be loaded once the current issuance has been recorded.
	if _, err = pool.Exec(t.Context(), `UPDATE allowance_plan_revisions SET created_at=CASE WHEN version=1 THEN $2::timestamptz WHEN version<10 THEN $3::timestamptz+version*interval '1 hour' WHEN version=10 THEN $4::timestamptz-interval '1 hour' ELSE clock_timestamp() END WHERE plan_id=$1`, plan.ID, anchor, previous.Add(-24*time.Hour), current); err != nil {
		t.Fatal(err)
	}
	moveAllowanceIntoPast(t, pool, policy.ID, anchor, 1)
	loaded, err := allowances.Get(t.Context(), f.sandboxID, f.customerID, f.meterKey)
	if err != nil || loaded.Current == nil || loaded.Pending == nil {
		t.Fatalf("trimmed history view=%#v,error=%v", loaded, err)
	}
	if loaded.Current.Quantity != 200 || loaded.Current.PlanVersion == nil || *loaded.Current.PlanVersion != 10 || loaded.Current.PlanKey == nil || *loaded.Current.PlanKey != key || !loaded.Current.EffectiveAt.Equal(current) {
		t.Fatalf("wrong current source after trimming: %#v", loaded.Current)
	}
	if loaded.Pending.Quantity != 300 || loaded.Pending.PlanVersion == nil || *loaded.Pending.PlanVersion != 11 || !loaded.Pending.EffectiveAt.Equal(loaded.NextPeriodAt) {
		t.Fatalf("wrong pending source after trimming: %#v", loaded.Pending)
	}
	rows, err := consumptiondb.New(pool).AllowancePlanRevisions(t.Context(), consumptiondb.AllowancePlanRevisionsParams{PlanID: plan.ID, MinimumVersion: 1, AllowanceID: policy.ID})
	if err != nil || len(rows) != 3 {
		t.Fatalf("trimmed revisions count=%d,error=%v; want baseline+predecessor+pending", len(rows), err)
	}
	if rows[0].Version != 1 || rows[1].Version != 10 || rows[2].Version != 11 {
		t.Fatalf("wrong retained revisions: %#v", rows)
	}
	balances := consumptionservices.NewBalanceService(consumptionrepositories.NewBalanceRepository(pool))
	balance, err := balances.Get(t.Context(), f.sandboxID, f.customerID, f.meterKey)
	if err != nil || balance.Quantity != 300 {
		t.Fatalf("trim changed carry: balance=%#v,error=%v; want200new+100carry", balance, err)
	}
	loaded, err = allowances.Get(t.Context(), f.sandboxID, f.customerID, f.meterKey)
	if err != nil || loaded.Current.Quantity != 200 || loaded.Pending.Quantity != 300 {
		t.Fatalf("subsequent trimmed read=%#v,error=%v", loaded, err)
	}
}
