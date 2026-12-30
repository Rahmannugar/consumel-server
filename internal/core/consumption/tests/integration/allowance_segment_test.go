//go:build integration

package integration_test

import (
	"errors"
	"testing"

	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/services"
	"github.com/Rahmannugar/consumel-server/internal/infra/database/testdb"
)

func TestSegmentMembershipProtectsCurrentGrantsAndExplicitEdits(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	ctx := t.Context()
	f := createBalanceFixture(t, pool)
	src := models.BalanceMutationSource{Type: models.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	plans := services.NewAllowancePlanService(repositories.NewAllowancePlanRepository(pool))
	single := services.NewAllowanceService(repositories.NewAllowanceRepository(pool))
	plan, err := plans.Create(ctx, f.sandboxID, src, models.AllowancePlanCreateRequest{Key: "gold", Name: "Gold", MeterKey: f.meterKey, IntervalUnit: "month", IntervalCount: 1, Quantity: 100, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	create := func(name string) models.Segment {
		s, err := plans.CreateSegment(ctx, f.sandboxID, plan.Key, models.SegmentCreate{Name: name, Version: 1})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	a, b := create("Pilot"), create("Team")
	if err = plans.Archive(ctx, f.sandboxID, plan.Key, 1); !errors.Is(err, models.ErrAllowancePlanInUse) {
		t.Fatal("segment must block plan archive", err)
	}
	page, err := plans.Segments(ctx, f.sandboxID, plan.Key, models.Segment{}.ID, 1)
	if err != nil || len(page.Segments) != 1 || page.NextCursor == nil {
		t.Fatal(page, err)
	}
	if _, err = plans.Members(ctx, f.liveID, plan.Key, a.ID, models.Segment{}.ID, 1); !errors.Is(err, models.ErrAllowancePlanNotFound) {
		t.Fatal("cross-environment read", err)
	}
	change := func(s models.Segment, action string, want error) models.Segment {
		t.Helper()
		out, err := plans.ChangeMembership(ctx, f.sandboxID, plan.Key, s.ID, src, models.MembershipChange{CustomerID: f.customerID, Action: action, Version: s.Version, PlanVersion: 1})
		if !errors.Is(err, want) {
			t.Fatalf("%s got %v want %v", action, err, want)
		}
		return out
	}
	stale := a
	a = change(a, "join", nil)
	change(stale, "join", models.ErrSegmentConflict)
	change(b, "join", models.ErrSegmentConflict)
	if err = plans.ArchiveSegment(ctx, f.sandboxID, plan.Key, a.ID, a.Version); !errors.Is(err, models.ErrSegmentConflict) {
		t.Fatal(err)
	}
	read := func() models.Allowance {
		out, err := single.Get(ctx, f.sandboxID, f.customerID, f.meterKey)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := read()
	a = change(a, "leave", nil)
	stopped := read()
	if stopped.Current == nil || !stopped.Current.Enabled || stopped.Pending == nil || stopped.Pending.Enabled || !stopped.Pending.EffectiveAt.Equal(before.NextPeriodAt) || stopped.AssignedPlan != nil {
		t.Fatalf("stop failed %+v", stopped)
	}
	// Move the isolated database clock past the renewal without waiting a month.
	if _, err = pool.Exec(ctx, `CREATE OR REPLACE FUNCTION consumption_entitlement_time() RETURNS timestamptz LANGUAGE sql STABLE AS $$
 SELECT statement_timestamp()+interval '32 days' $$`); err != nil {
		t.Fatal(err)
	}
	expired := read()
	if expired.Current == nil || expired.Current.Enabled || expired.Pending != nil {
		t.Fatalf("renewal after removal: %+v", expired)
	}
	var disabledPeriods int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM allowance_periods WHERE allowance_id=$1 AND grant_id IS NULL AND quantity=0", expired.ID).Scan(&disabledPeriods); err != nil || disabledPeriods != 1 {
		t.Fatal("unexpected issuance after removal", disabledPeriods, err)
	}
	old := a
	a = change(a, "join", nil)
	change(old, "leave", models.ErrSegmentConflict)
	restored := read()
	if restored.Pending == nil || !restored.Pending.Enabled || restored.AssignedPlan == nil {
		t.Fatal(restored)
	}
	override, err := single.Save(ctx, f.sandboxID, f.customerID, f.meterKey, src, models.AllowanceRequest{StartsAt: before.StartsAt, Version: restored.Version, Quantity: 500, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	members, err := plans.Members(ctx, f.sandboxID, plan.Key, a.ID, models.Segment{}.ID, 10)
	if err != nil || len(members.Members) != 1 || members.Members[0].Managed {
		t.Fatal(members, err)
	}
	a = change(a, "leave", nil)
	if got := read(); got.Version != override.Version || got.Pending == nil || got.Pending.Quantity != 500 {
		t.Fatal(got)
	}
	change(b, "join", models.ErrSegmentConflict)
	if err = plans.ArchiveSegment(ctx, f.sandboxID, plan.Key, a.ID, a.Version); err != nil {
		t.Fatal(err)
	}
	var grants int
	if err = pool.QueryRow(ctx, "SELECT count(*) FROM entitlement_grants").Scan(&grants); err != nil || grants != 1 {
		t.Fatal("duplicate grant", grants, err)
	}
}
