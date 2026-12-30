//go:build integration

package integration_test

import (
	"log/slog"
	"testing"

	"github.com/Rahmannugar/consumel-server/internal/infra/database/testdb"
	"github.com/Rahmannugar/consumel-server/internal/infra/retention"
	"github.com/google/uuid"
)

func TestRetentionUsesSeparatePublicationAndTerminalClocks(t *testing.T) {
	pool := testdb.OpenMigratedDatabase(t)
	ctx := t.Context()
	_, err := pool.Exec(ctx, `
 INSERT INTO outbox_events(id,event_type,aggregate_type,aggregate_id,payload,occurred_at,published_at)
 SELECT gen_random_uuid(),'test','test',gen_random_uuid(),'{}',now()-interval '10 days',published
 FROM (VALUES (NULL::timestamptz),(now()-interval '6 days'),(now()-interval '8 days')) AS p(published);
 INSERT INTO email_deliveries(id,template,encrypted_payload,payload_nonce,expires_at,created_at,status,updated_at)
 SELECT gen_random_uuid(),'welcome','x',decode(repeat('00',12),'hex'),now(),now()-interval '10 days',s,now()-age
 FROM unnest(ARRAY['pending','processing','retrying','delivered','expired','failed']) s
 CROSS JOIN unnest(ARRAY[interval '6 days',interval '8 days']) age;`)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var locked uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT id FROM email_deliveries WHERE status='failed' ORDER BY updated_at LIMIT 1 FOR UPDATE`).Scan(&locked); err != nil {
		t.Fatal(err)
	}
	worker := retention.New(pool, nil, slog.Default())
	check := func(events, jobs int) {
		t.Helper()
		gotEvents, gotJobs, err := worker.Sweep(ctx)
		if err != nil || gotEvents != events || gotJobs != jobs {
			t.Fatalf("deleted events=%d jobs=%d err=%v, want %d and %d", gotEvents, gotJobs, err, events, jobs)
		}
	}
	check(1, 2)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	check(0, 1)
	check(0, 0)
	var active, recent, unpublished int
	err = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending','processing','retrying')),count(*) FILTER (WHERE updated_at > now()-interval '7 days'),(SELECT count(*) FROM outbox_events WHERE published_at IS NULL) FROM email_deliveries`).Scan(&active, &recent, &unpublished)
	if err != nil || active != 6 || recent != 6 || unpublished != 1 {
		t.Fatalf("active=%d recent=%d unpublished=%d err=%v", active, recent, unpublished, err)
	}
}
