-- name: AllowanceByBalance :one
SELECT * FROM recurring_allowances WHERE balance_id=$1;

-- name: DatabaseTime :one
SELECT consumption_entitlement_time()::timestamptz;

-- name: CaptureEntitlementTime :one
SELECT set_config('consumel.entitlement_at', COALESCE(NULLIF(current_setting('consumel.entitlement_at', true), ''), clock_timestamp()::text), true)::text;

-- name: CreateAllowance :one
INSERT INTO recurring_allowances(id,balance_id,anchor_at,next_period_at,version)
VALUES($1,$2,$3,$3,1) RETURNING *;

-- name: IncrementAllowanceVersion :one
UPDATE recurring_allowances SET version=version+1 WHERE id=$1 AND version=$2 RETURNING *;

-- name: InsertAllowanceRevision :exec
INSERT INTO allowance_revisions(allowance_id,version,effective_at,quantity,rollover_cap,enabled,source_type,source_id,interval_unit,interval_count,schedule_anchor_at,plan_id,source_kind,plan_version)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14);

-- name: EffectiveAllowanceRevision :one
SELECT * FROM allowance_revisions WHERE allowance_id=$1 AND effective_at<=$2
ORDER BY effective_at DESC,version DESC LIMIT 1;

-- name: PendingAllowanceRevision :one
SELECT * FROM allowance_revisions WHERE allowance_id=$1 AND effective_at>$2
ORDER BY effective_at,version DESC LIMIT 1;

-- name: LastAllowancePeriod :one
SELECT p.*, COALESCE(g.remaining_quantity,0)::bigint AS remaining_quantity
FROM allowance_periods p LEFT JOIN entitlement_grants g ON g.id=p.grant_id
WHERE p.allowance_id=$1 ORDER BY p.period_start DESC LIMIT 1;

-- name: InsertAllowanceGrant :one
INSERT INTO entitlement_grants(id,balance_id,source_type,granted_quantity,remaining_quantity,expires_at)
VALUES($1,$2,'recurring_allowance',$3,$3,$4) RETURNING *;

-- name: InsertAllowancePeriod :exec
INSERT INTO allowance_periods(allowance_id,period_start,period_end,revision,quantity,carried_quantity,skipped_periods,grant_id,plan_id,plan_version)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10);

-- name: AdvanceAllowance :execrows
UPDATE recurring_allowances
SET next_period_at=$2,retry_at=now(),retry_attempts=0,renewal_claim_id=NULL
WHERE id=$1 AND (sqlc.narg(claim_id)::uuid IS NULL OR
 (renewal_claim_id=sqlc.narg(claim_id) AND retry_at>clock_timestamp()));

-- name: DueAllowanceBalances :many
WITH due AS (
SELECT a.id FROM recurring_allowances a
JOIN balances b ON b.id=a.balance_id
JOIN project_environment_meters m ON m.project_environment_id=b.project_environment_id AND m.meter_id=b.meter_id AND m.archived_at IS NULL
JOIN project_environments e ON e.id=b.project_environment_id
JOIN projects p ON p.id=e.project_id
JOIN organizations o ON o.id=p.organization_id AND o.deleted_at IS NULL AND o.suspended_at IS NULL
WHERE a.next_period_at<=now() AND a.retry_at<=now()
ORDER BY a.next_period_at,a.id LIMIT $1 FOR UPDATE OF a SKIP LOCKED
)
UPDATE recurring_allowances AS claim
SET renewal_claim_id=gen_random_uuid(),retry_at=clock_timestamp()+interval '10 seconds'
FROM due WHERE claim.id=due.id
RETURNING claim.balance_id,claim.retry_attempts,claim.renewal_claim_id;

-- name: HeartbeatAllowanceRenewal :execrows
UPDATE recurring_allowances SET retry_at=clock_timestamp()+interval '10 seconds'
WHERE balance_id=$1 AND renewal_claim_id=$2 AND retry_at>clock_timestamp();

-- name: DelayAllowanceRetry :execrows
UPDATE recurring_allowances
SET retry_at=clock_timestamp()+interval '1 minute',
    retry_attempts=LEAST(retry_attempts,2147483646)+1,renewal_claim_id=NULL
WHERE balance_id=$1 AND renewal_claim_id=$2 AND retry_at>clock_timestamp();

-- name: CustomerAllowanceBalances :many
SELECT b.id FROM balances b JOIN customers c ON c.id=b.customer_id
JOIN recurring_allowances a ON a.balance_id=b.id
JOIN project_environment_meters m ON m.project_environment_id=b.project_environment_id AND m.meter_id=b.meter_id AND m.archived_at IS NULL
WHERE b.project_environment_id=$1 AND c.customer_id=$2 AND a.next_period_at<=now()
ORDER BY b.id;

-- name: ActiveAllowanceBalanceForUpdate :one
SELECT b.* FROM balances b
JOIN project_environment_meters m ON m.project_environment_id=b.project_environment_id AND m.meter_id=b.meter_id AND m.archived_at IS NULL
JOIN project_environments e ON e.id=b.project_environment_id
JOIN projects p ON p.id=e.project_id
JOIN organizations o ON o.id=p.organization_id AND o.deleted_at IS NULL AND o.suspended_at IS NULL
WHERE b.id=$1 FOR UPDATE OF b;

-- name: ListAllowancePeriods :many
SELECT p.*,r.source_type,r.source_id,r.source_kind,pl.plan_key,pr.name AS plan_name
FROM allowance_periods p
JOIN allowance_revisions r ON r.allowance_id=p.allowance_id AND r.version=p.revision
LEFT JOIN allowance_plans pl ON pl.id=p.plan_id
LEFT JOIN allowance_plan_revisions pr ON pr.plan_id=p.plan_id AND pr.version=p.plan_version
WHERE p.allowance_id=sqlc.arg(allowance_id)
 AND (sqlc.narg(before_start)::timestamptz IS NULL OR p.period_start<sqlc.narg(before_start)::timestamptz)
ORDER BY p.period_start DESC LIMIT sqlc.arg(page_size);

-- name: DueSubjectAllowanceBalance :one
SELECT b.id FROM balances b JOIN customers c ON c.id=b.customer_id
JOIN recurring_allowances a ON a.balance_id=b.id
JOIN meters m ON m.id=b.meter_id
JOIN project_environment_meters pem ON pem.project_environment_id=b.project_environment_id AND pem.meter_id=b.meter_id AND pem.archived_at IS NULL
WHERE b.project_environment_id=$1 AND c.customer_id=$2 AND m.meter_key=$3 AND a.next_period_at<=now();

-- name: AllowanceRevisionByVersion :one
SELECT * FROM allowance_revisions WHERE allowance_id=$1 AND version=$2;
