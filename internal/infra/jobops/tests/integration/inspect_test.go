//go:build integration

package integration_test

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/Rahmannugar/consumel-server/internal/infra/database/testdb"
	"github.com/Rahmannugar/consumel-server/internal/infra/emaildelivery"
	"github.com/Rahmannugar/consumel-server/internal/infra/jobops"
	"github.com/google/uuid"
)

func TestInspectionAndConcurrentDispatchRecovery(t *testing.T) {
	ctx := t.Context()
	pool := testdb.OpenMigratedDatabase(t)
	id := uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO email_deliveries(id,template,encrypted_payload,payload_nonce,expires_at,status,attempts,processing_started_at,processing_heartbeat_at,processing_claim_id,last_error)
 VALUES($1,'welcome','private',decode(repeat('00',12),'hex'),now()+interval '1 hour','processing',2,now()-interval '5 minutes',now(),gen_random_uuid(),'private')`, id)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		r, err := jobops.Inspect(ctx, pool, "email", &id)
		if err != nil || len(r.Jobs) != 1 || r.Jobs[0].State != want || r.Jobs[0].Counter != 2 {
			t.Fatal(r, err)
		}
		b, err := json.Marshal(r)
		if err != nil || strings.Contains(string(b), "private") {
			t.Fatal("unsafe projection", err)
		}
	}
	refuse := func() {
		t.Helper()
		if err := emaildelivery.RecoverDispatch(ctx, pool, id); !errors.Is(err, emaildelivery.ErrRecoveryUnavailable) {
			t.Fatal("unsafe recovery", err)
		}
	}
	check("processing")
	refuse()
	if _, err = pool.Exec(ctx, `UPDATE email_deliveries SET processing_heartbeat_at=now()-interval '2 minutes'`); err != nil {
		t.Fatal(err)
	}
	check("lease_expired")
	var wg sync.WaitGroup
	results := make(chan error, 6)
	for range 6 {
		wg.Go(func() { results <- emaildelivery.RecoverDispatch(ctx, pool, id) })
	}
	wg.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else if !errors.Is(err, emaildelivery.ErrRecoveryUnavailable) {
			t.Fatal(err)
		}
	}
	outbox, err := jobops.Inspect(ctx, pool, "outbox", nil)
	if err != nil || accepted != 1 || len(outbox.Jobs) != 1 || outbox.Jobs[0].State != "ready" {
		t.Fatal(accepted, outbox, err)
	}
	check("lease_expired")
	if _, err = pool.Exec(ctx, `UPDATE outbox_events SET published_at=now()`); err != nil {
		t.Fatal(err)
	}
	refuse()
	if _, err = pool.Exec(ctx, `UPDATE outbox_events SET published_at=now()-interval '3 minutes'`); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"failed", "delivered", "expired", "retrying"} {
		if _, err = pool.Exec(ctx, `UPDATE email_deliveries SET status=$1,next_attempt_at=now()+interval '1 hour'`, status); err != nil {
			t.Fatal(err)
		}
		check(status)
		refuse()
	}
	if _, err = pool.Exec(ctx, `UPDATE email_deliveries SET status='processing',next_attempt_at=now(),provider_message_id='private'`); err != nil {
		t.Fatal(err)
	}
	check("receipt_recorded")
	refuse()
	if _, err = pool.Exec(ctx, `INSERT INTO outbox_events(id,event_type,aggregate_type,aggregate_id,payload)
 SELECT gen_random_uuid(),'test','test',gen_random_uuid(),'{}' FROM generate_series(1,52)`); err != nil {
		t.Fatal(err)
	}
	page, err := jobops.Inspect(ctx, pool, "outbox", nil)
	if err != nil || len(page.Jobs) != 50 || !page.Truncated {
		t.Fatal(page, err)
	}
	if _, err = jobops.Inspect(ctx, pool, "allowance", &id); !errors.Is(err, jobops.ErrNotFound) {
		t.Fatal("missing job", err)
	}
	if _, err = jobops.Inspect(ctx, pool, "email", nil); err != nil {
		t.Fatal(err)
	}
}
