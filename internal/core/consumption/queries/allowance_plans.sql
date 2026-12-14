-- name: CreateAllowancePlan :one
INSERT INTO allowance_plans(id,project_environment_id,meter_id,plan_key,name,interval_unit,interval_count,version)
VALUES($1,$2,$3,$4,$5,$6,$7,1) RETURNING *;

-- name: AllowancePlanByKey :one
SELECT p.*,m.meter_key,r.quantity,r.rollover_cap,r.enabled
FROM allowance_plans p JOIN meters m ON m.id=p.meter_id
JOIN project_environment_meters pem ON pem.project_environment_id=p.project_environment_id AND pem.meter_id=p.meter_id AND pem.archived_at IS NULL
JOIN allowance_plan_revisions r ON r.plan_id=p.id AND r.version=p.version
WHERE p.project_environment_id=$1 AND p.plan_key=$2 AND p.archived_at IS NULL;

-- name: LockAllowancePlanByID :one
SELECT * FROM allowance_plans WHERE id=$1 FOR SHARE;

-- name: LockAllowancePlanForUpdate :one
SELECT p.* FROM allowance_plans p WHERE p.project_environment_id=$1 AND p.plan_key=$2 AND p.archived_at IS NULL
AND EXISTS(SELECT 1 FROM project_environment_meters pem WHERE pem.project_environment_id=p.project_environment_id AND pem.meter_id=p.meter_id AND pem.archived_at IS NULL)
FOR UPDATE;

-- name: UpdateAllowancePlan :one
UPDATE allowance_plans SET name=$2,version=version+1,updated_at=clock_timestamp() WHERE id=$1 RETURNING *;

-- name: InsertAllowancePlanRevision :exec
INSERT INTO allowance_plan_revisions(plan_id,version,name,quantity,rollover_cap,enabled,source_type,source_id,created_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9);

-- name: AllowancePlanRevisions :many
WITH boundary AS (
 SELECT COALESCE((SELECT period_start FROM allowance_periods WHERE allowance_id=sqlc.arg(allowance_id) ORDER BY period_start DESC LIMIT 1),anchor_at) AS at
 FROM recurring_allowances WHERE id=sqlc.arg(allowance_id)
)
SELECT r.* FROM allowance_plan_revisions r WHERE r.plan_id=sqlc.arg(plan_id)
AND r.version>=sqlc.arg(minimum_version)
AND (r.version=sqlc.arg(minimum_version) OR r.created_at>=(SELECT at FROM boundary)
 OR r.version=(SELECT r2.version FROM allowance_plan_revisions r2 WHERE r2.plan_id=sqlc.arg(plan_id) AND r2.created_at<=(SELECT at FROM boundary) ORDER BY r2.created_at DESC,r2.version DESC LIMIT 1))
ORDER BY r.created_at,r.version;

-- name: ListAllowancePlans :many
SELECT p.*,m.meter_key,r.quantity,r.rollover_cap,r.enabled
FROM allowance_plans p JOIN meters m ON m.id=p.meter_id
JOIN project_environment_meters pem ON pem.project_environment_id=p.project_environment_id AND pem.meter_id=p.meter_id AND pem.archived_at IS NULL
JOIN allowance_plan_revisions r ON r.plan_id=p.id AND r.version=p.version
WHERE p.project_environment_id=sqlc.arg(environment_id) AND p.archived_at IS NULL
AND (sqlc.arg(meter_key)::text='' OR m.meter_key=sqlc.arg(meter_key))
AND (sqlc.narg(before_created)::timestamptz IS NULL OR (p.created_at,p.id)<(sqlc.narg(before_created),sqlc.narg(before_id)::uuid))
ORDER BY p.created_at DESC,p.id DESC LIMIT sqlc.arg(page_size);

-- name: AllowancePlanMeter :one
SELECT m.id FROM meters m JOIN project_environment_meters pem ON pem.meter_id=m.id AND pem.project_environment_id=$1 AND pem.archived_at IS NULL
WHERE m.meter_key=$2;

-- name: ListAllowancePlanAssignments :many
WITH candidates AS (
    SELECT a.id FROM recurring_allowances a
    WHERE a.assigned_plan_id = sqlc.arg(plan_id) AND a.id > sqlc.arg(after_id)
    UNION
    SELECT r.allowance_id FROM allowance_revisions r
    WHERE r.plan_id = sqlc.arg(plan_id) AND r.allowance_id > sqlc.arg(after_id)
)
SELECT a.id AS allowance_id, c.customer_id, c.name AS customer_name,
       COALESCE(a.assigned_plan_id = p.id, false)::boolean AS retained,
       COALESCE(current_source.plan_id = p.id, false)::boolean AS current,
       COALESCE(pending_source.plan_id = p.id, false)::boolean AS pending,
       CASE WHEN pending_source.plan_id = p.id THEN pending_source.effective_at END::timestamptz AS pending_effective_at
FROM candidates
JOIN recurring_allowances a ON a.id = candidates.id
JOIN allowance_plans p ON p.id = sqlc.arg(plan_id)
JOIN balances b ON b.id = a.balance_id AND b.project_environment_id = p.project_environment_id AND b.meter_id = p.meter_id
JOIN customers c ON c.id = b.customer_id AND c.project_environment_id = b.project_environment_id
LEFT JOIN LATERAL (
    SELECT r.plan_id FROM allowance_revisions r
    WHERE r.allowance_id = a.id AND r.effective_at <= statement_timestamp()
    ORDER BY r.effective_at DESC, r.version DESC LIMIT 1
) current_source ON true
LEFT JOIN LATERAL (
    SELECT r.plan_id, r.effective_at FROM allowance_revisions r
    WHERE r.allowance_id = a.id AND r.effective_at > statement_timestamp()
    ORDER BY r.effective_at, r.version DESC LIMIT 1
) pending_source ON true
WHERE a.assigned_plan_id = p.id OR current_source.plan_id = p.id OR pending_source.plan_id = p.id
ORDER BY a.id LIMIT sqlc.arg(page_size);

-- name: AllowancePlanAuditID :one
SELECT id FROM allowance_plans WHERE project_environment_id = $1 AND plan_key = $2;

-- name: ListAllowancePlanRevisions :many
SELECT version, name, quantity, rollover_cap, enabled, source_type, source_id, created_at
FROM allowance_plan_revisions
WHERE plan_id = sqlc.arg(plan_id) AND (sqlc.narg(before_version)::bigint IS NULL OR version < sqlc.narg(before_version))
ORDER BY version DESC LIMIT sqlc.arg(page_size);

-- name: ArchiveAllowancePlan :exec
UPDATE allowance_plans SET archived_at=clock_timestamp(),updated_at=clock_timestamp() WHERE id=$1;

-- name: AssignAllowancePlan :exec
UPDATE recurring_allowances SET assigned_plan_id=$2 WHERE id=$1;

-- name: AllowanceRevisionTimeline :many
WITH boundary AS (
 SELECT COALESCE((SELECT period_start FROM allowance_periods WHERE allowance_id=$1 ORDER BY period_start DESC LIMIT 1),anchor_at) AS at
 FROM recurring_allowances WHERE id=$1
)
SELECT DISTINCT ON (r.effective_at) r.* FROM allowance_revisions r WHERE r.allowance_id=$1
AND (r.effective_at>=(SELECT at FROM boundary) OR r.version=(SELECT r2.version FROM allowance_revisions r2 WHERE r2.allowance_id=$1 AND r2.effective_at<=(SELECT at FROM boundary) ORDER BY r2.effective_at DESC,r2.version DESC LIMIT 1))
ORDER BY r.effective_at,r.version DESC;

-- name: AllowancePlanHistoryIdentity :one
SELECT plan_key,name FROM allowance_plans WHERE id=$1;
