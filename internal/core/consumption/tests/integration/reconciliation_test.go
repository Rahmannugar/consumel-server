//go:build integration

package integration_test

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/services"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestReconciliationIsAtomicAcrossConcurrentRetries(t *testing.T) {
	ctx := t.Context()
	pool := openConsumptionDatabase(t)
	f := createBalanceFixture(t, pool)
	env := f.liveID
	balances := services.NewBalanceService(repositories.NewBalanceRepository(pool))
	consume := services.NewConsumeService(repositories.NewConsumeRepository(pool))
	service := services.NewReconciliationService(repositories.NewReconciliationRepository(pool))
	source := models.BalanceMutationSource{Type: models.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	request := models.ReconciliationRequest{Reason: "Export failed after authorization"}
	// Only exact sets after this debit can block restoration.
	if _, err := balances.Set(ctx, env, source, f.customerID, f.meterKey, models.SetBalanceRequest{Quantity: 10}); err != nil {
		t.Fatal(err)
	}
	key := newV7(t).String()
	debit := models.ConsumeRequest{CustomerID: f.customerID, MeterKey: f.meterKey, Quantity: 4}
	original, replayed, err := consume.Consume(ctx, env, uuid.Nil, key, debit)
	if err != nil || replayed || !original.Billable || original.BalanceDebited != 4 {
		t.Fatalf("original consumption = %+v, replayed %t, error %v", original, replayed, err)
	}
	if _, err := service.Get(ctx, f.sandboxID, original.ID); !errors.Is(err, models.ErrReconciliationNotFound) {
		t.Fatalf("cross-environment preview: %v", err)
	}
	if _, _, err := service.Reconcile(ctx, f.sandboxID, original.ID, source, request); !errors.Is(err, models.ErrReconciliationNotFound) {
		t.Fatalf("cross-environment reconciliation: %v", err)
	}
	if _, _, err := service.Reconcile(ctx, env, original.ID, source, models.ReconciliationRequest{Reason: "  "}); !errors.Is(err, models.ErrReconciliationInvalid) {
		t.Fatalf("blank reason: %v", err)
	}
	checkPending := func() {
		t.Helper()
		preview, err := service.Get(ctx, env, original.ID)
		if err != nil || preview.EventID != original.ID || preview.Status != "eligible" || preview.RestoredQuantity != 4 || preview.ReconciledAt != nil {
			t.Fatalf("preview = %+v, error %v", preview, err)
		}
		assertReconciliationBalance(t, balances, env, f.customerID, f.meterKey, 6)
		assertReconciliationEvents(t, pool, original.ID, 0)
	}
	checkPending()
	// A publication failure must also roll back grant restoration and the replay record.
	if _, err := pool.Exec(ctx, "ALTER TABLE outbox_events ADD CONSTRAINT reject_reconciliation CHECK (event_type <> 'usage.reconciled.v1')"); err != nil {
		t.Fatal(err)
	}
	var constraint *pgconn.PgError
	if _, _, err := service.Reconcile(ctx, env, original.ID, source, request); !errors.As(err, &constraint) || constraint.ConstraintName != "reject_reconciliation" {
		t.Fatalf("expected outbox constraint to fail, got %v", err)
	}
	checkPending()
	if _, err := pool.Exec(ctx, "ALTER TABLE outbox_events DROP CONSTRAINT reject_reconciliation"); err != nil {
		t.Fatal(err)
	}

	// A later addition must survive the correction of the earlier debit.
	addBalance(t, balances, env, f.customerID, f.meterKey, 2)
	const attempts = 8
	type attempt struct {
		result   models.Reconciliation
		replayed bool
		err      error
	}
	results := make(chan attempt, attempts)
	start := make(chan struct{})
	for range attempts {
		go func() {
			<-start
			result, replayed, err := service.Reconcile(ctx, env, original.ID, source, request)
			results <- attempt{result, replayed, err}
		}()
	}
	close(start)
	writes := 0
	var first models.Reconciliation
	for range attempts {
		a := <-results
		if a.err != nil {
			t.Errorf("reconcile: %v", a.err)
			continue
		}
		if !a.replayed {
			writes++
		}
		if first.EventID == uuid.Nil {
			first = a.result
		}
		if !reflect.DeepEqual(first, a.result) {
			t.Errorf("replayed %+v, want %+v", a.result, first)
		}
	}
	if writes != 1 || first.Status != "reconciled" || first.EventID != original.ID || first.Quantity != 4 || first.RestoredQuantity != 4 ||
		first.ReconciledAt == nil || first.Reason == nil || *first.Reason != request.Reason || first.SourceType == nil || *first.SourceType != source.Type ||
		first.SourceID == nil || *first.SourceID != source.ActorID {
		t.Fatalf("writes = %d, result = %+v", writes, first)
	}
	if got, err := service.Get(ctx, env, original.ID); err != nil || !reflect.DeepEqual(got, first) {
		t.Fatalf("stored reconciliation = %+v, error %v", got, err)
	}
	if _, _, err := service.Reconcile(ctx, env, original.ID, source, models.ReconciliationRequest{Reason: "Different cause"}); !errors.Is(err, models.ErrReconciliationConflict) {
		t.Fatalf("changed reason: %v", err)
	}
	replay, replayed, err := consume.Consume(ctx, env, uuid.Nil, key, debit)
	if err != nil || !replayed || !reflect.DeepEqual(replay, original) {
		t.Fatalf("original consume replay = %+v, replayed %t, error %v", replay, replayed, err)
	}
	operations := services.NewOperationService(repositories.NewOperationRepository(pool), nil)
	history, _, err := operations.List(ctx, env, nil, 10, models.OperationListFilter{}, "", "")
	if err != nil || len(history) != 1 || history[0].ID != original.ID || !history[0].Reconciled ||
		history[0].Status != models.OperationStatusAccepted || history[0].BalanceDebited != 4 || !history[0].Billable {
		t.Fatalf("operation history = %+v, error %v", history, err)
	}
	assertReconciliationBalance(t, balances, env, f.customerID, f.meterKey, 12)
	assertReconciliationEvents(t, pool, original.ID, 1)
	activity, _, err := balances.ListActivity(ctx, env, f.customerID, f.meterKey, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	entries := 0
	for _, a := range activity {
		if a.Kind != "reconciliation" {
			continue
		}
		entries++
		if a.QuantityChange != 4 || a.ResultingQuantity == nil || *a.ResultingQuantity != 12 || a.SourceType != source.Type || a.SourceID == nil || *a.SourceID != source.ActorID {
			t.Fatalf("unexpected reconciliation activity: %+v", a)
		}
	}
	if entries != 1 {
		t.Fatalf("expected one reconciliation in %+v", activity)
	}
}

func assertReconciliationBalance(t *testing.T, balances *services.BalanceService, env uuid.UUID, customer, meter string, want int64) {
	t.Helper()
	balance, err := balances.Get(t.Context(), env, customer, meter)
	if err != nil || balance.Quantity != want {
		t.Fatalf("%s balance = %+v, want %d, error %v", meter, balance, want, err)
	}
}

func assertReconciliationEvents(t *testing.T, pool *pgxpool.Pool, event uuid.UUID, want int) {
	t.Helper()
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM outbox_events WHERE event_type='usage.reconciled.v1' AND aggregate_id=$1", event).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != want {
		t.Fatalf("reconciliation events = %d, want %d", count, want)
	}
}

func TestReconciliationRestoresOnlyUnexpiredFundedUnits(t *testing.T) {
	ctx := t.Context()
	pool := openConsumptionDatabase(t)
	f := createBalanceFixture(t, pool)
	env := f.sandboxID
	addConsumptionMeters(t, pool, env)
	balances := services.NewBalanceService(repositories.NewBalanceRepository(pool))
	consume := services.NewConsumeService(repositories.NewConsumeRepository(pool))
	service := services.NewReconciliationService(repositories.NewReconciliationRepository(pool))
	source := models.BalanceMutationSource{Type: models.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	request := models.ReconciliationRequest{Reason: "Report generation failed"}

	// A hybrid event may refer to a balance without having debited any grants.
	unfunded, _, err := consume.Consume(ctx, env, uuid.Nil, newV7(t).String(), models.ConsumeRequest{
		CustomerID: f.customerID, MeterKey: "seats", Quantity: 1,
	})
	if err != nil || unfunded.BalanceDebited != 0 {
		t.Fatalf("unfunded hybrid consume = %+v, error %v", unfunded, err)
	}
	if result, _, err := service.Reconcile(ctx, env, unfunded.ID, source, request); err != nil || result.UnfundedQuantity != 1 || result.RestoredQuantity != 0 {
		t.Fatalf("unfunded hybrid result = %+v, error %v", result, err)
	}
	assertReconciliationBalance(t, balances, env, f.customerID, "seats", 0)
	assertReconciliationEvents(t, pool, unfunded.ID, 1)

	expires := time.Now().Add(time.Hour)
	if _, _, err := balances.Add(ctx, env, source, newV7(t).String(), models.AddBalanceRequest{
		CustomerID: f.customerID, MeterKey: "seats", Quantity: 2, ExpiresAt: &expires,
	}); err != nil {
		t.Fatal(err)
	}
	addBalance(t, balances, env, f.customerID, "seats", 3)
	hybrid, _, err := consume.Consume(ctx, env, uuid.Nil, newV7(t).String(), models.ConsumeRequest{
		CustomerID: f.customerID, MeterKey: "seats", Quantity: 7,
	})
	if err != nil || hybrid.BalanceDebited != 5 {
		t.Fatalf("hybrid consume = %+v, error %v", hybrid, err)
	}
	preview, err := service.Get(ctx, env, hybrid.ID)
	if err != nil || preview.RestoredQuantity != 5 || preview.UnfundedQuantity != 2 {
		t.Fatalf("hybrid preview = %+v, error %v", preview, err)
	}
	// The preview is advisory. A grant that expires before confirmation stays unavailable.
	if tag, err := pool.Exec(ctx, "UPDATE entitlement_grants SET expires_at=now()-interval '1 minute' WHERE expires_at IS NOT NULL"); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("expire grant: %v, %v", tag, err)
	}
	result, replayed, err := service.Reconcile(ctx, env, hybrid.ID, source, request)
	if err != nil || replayed || result.Status != "reconciled" || result.Quantity != 7 || result.RestoredQuantity != 3 || result.ExpiredQuantity != 2 || result.UnfundedQuantity != 2 {
		t.Fatalf("hybrid result = %+v, replayed %t, error %v", result, replayed, err)
	}
	assertReconciliationBalance(t, balances, env, f.customerID, "seats", 3)
	grants, _, err := balances.ListGrants(ctx, env, f.customerID, "seats", nil, 10)
	if err != nil || len(grants) != 2 {
		t.Fatalf("grants = %+v, error %v", grants, err)
	}
	for _, grant := range grants {
		if grant.ExpiresAt != nil && grant.RemainingQuantity != 0 || grant.ExpiresAt == nil && grant.RemainingQuantity != 3 {
			t.Fatalf("incorrect grant restoration: %+v", grant)
		}
	}
	// A later exact set must not turn a committed reconciliation into a new review.
	if _, err := balances.Set(ctx, env, source, f.customerID, "seats", models.SetBalanceRequest{Quantity: 1}); err != nil {
		t.Fatal(err)
	}
	replay, replayed, err := service.Reconcile(ctx, env, hybrid.ID, source, request)
	if err != nil || !replayed || !reflect.DeepEqual(replay, result) {
		t.Fatalf("hybrid replay after adjustment = %+v, replayed %t, error %v", replay, replayed, err)
	}
	assertReconciliationBalance(t, balances, env, f.customerID, "seats", 1)
	assertReconciliationEvents(t, pool, hybrid.ID, 1)

	postpaid, _, err := consume.Consume(ctx, env, uuid.Nil, newV7(t).String(), models.ConsumeRequest{
		CustomerID: f.customerID, MeterKey: "bandwidth_gb", Quantity: 9,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, replayed, err = service.Reconcile(ctx, env, postpaid.ID, source, request)
	if err != nil || replayed || result.Status != "reconciled" || result.Quantity != 9 || result.RestoredQuantity != 0 || result.ExpiredQuantity != 0 || result.UnfundedQuantity != 9 {
		t.Fatalf("postpaid result = %+v, replayed %t, error %v", result, replayed, err)
	}
	if _, err := balances.Get(ctx, env, f.customerID, "bandwidth_gb"); !errors.Is(err, models.ErrBalanceNotFound) {
		t.Fatalf("postpaid balance: %v", err)
	}
	assertReconciliationEvents(t, pool, postpaid.ID, 1)
}

func TestReconciliationRejectsDeniedAndUnsafeReversals(t *testing.T) {
	ctx := t.Context()
	pool := openConsumptionDatabase(t)
	f := createBalanceFixture(t, pool)
	env := f.sandboxID
	addConsumptionMeters(t, pool, env)
	balances := services.NewBalanceService(repositories.NewBalanceRepository(pool))
	consume := services.NewConsumeService(repositories.NewConsumeRepository(pool))
	service := services.NewReconciliationService(repositories.NewReconciliationRepository(pool))
	source := models.BalanceMutationSource{Type: models.BalanceSourceDashboardUser, ActorID: allowanceOwner(t, pool)}
	request := models.ReconciliationRequest{Reason: "Import timed out"}
	debit := models.ConsumeRequest{CustomerID: f.customerID, MeterKey: f.meterKey, Quantity: 1}
	key := newV7(t)
	if _, _, err := consume.Consume(ctx, env, uuid.Nil, key.String(), debit); !errors.Is(err, models.ErrInsufficientBalance) {
		t.Fatalf("expected denial: %v", err)
	}
	var denied uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT id FROM consumption_operations WHERE project_environment_id=$1 AND idempotency_key=$2", env, key).Scan(&denied); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(ctx, env, denied); !errors.Is(err, models.ErrReconciliationDenied) {
		t.Fatalf("preview denied operation: %v", err)
	}
	if _, _, err := service.Reconcile(ctx, env, denied, source, request); !errors.Is(err, models.ErrReconciliationDenied) {
		t.Fatalf("reconcile denied operation: %v", err)
	}
	assertReconciliationEvents(t, pool, denied, 0)

	for _, tc := range []struct {
		code, meter string
		balance     int64
	}{
		{"balance_reset", f.meterKey, 12},
		{"allocation_missing", f.archivableMeterKey, 0},
		{"overflow", "seats", math.MaxInt64},
	} {
		t.Run(tc.code, func(t *testing.T) {
			addBalance(t, balances, env, f.customerID, tc.meter, 1)
			debit.MeterKey = tc.meter
			event, _, err := consume.Consume(ctx, env, uuid.Nil, newV7(t).String(), debit)
			if err != nil || event.BalanceDebited != 1 {
				t.Fatalf("consume = %+v, error %v", event, err)
			}
			switch tc.code {
			case "balance_reset":
				if _, err := balances.Set(ctx, env, source, f.customerID, tc.meter, models.SetBalanceRequest{Quantity: tc.balance}); err != nil {
					t.Fatal(err)
				}
			case "allocation_missing":
				if tag, err := pool.Exec(ctx, "DELETE FROM consumption_grant_allocations WHERE consumption_operation_id=$1", event.ID); err != nil || tag.RowsAffected() != 1 {
					t.Fatalf("remove allocation: %v, %v", tag, err)
				}
			case "overflow":
				addBalance(t, balances, env, f.customerID, tc.meter, tc.balance)
			}
			preview, err := service.Get(ctx, env, event.ID)
			if err != nil || preview.Status != "review_required" || preview.ReviewCode == nil || *preview.ReviewCode != tc.code {
				t.Fatalf("review preview = %+v, error %v", preview, err)
			}
			if _, _, err := service.Reconcile(ctx, env, event.ID, source, request); !errors.Is(err, models.ErrReconciliationReview) {
				t.Fatalf("reconcile unsafe reversal: %v", err)
			}
			assertReconciliationBalance(t, balances, env, f.customerID, tc.meter, tc.balance)
			assertReconciliationEvents(t, pool, event.ID, 0)
		})
	}
}
