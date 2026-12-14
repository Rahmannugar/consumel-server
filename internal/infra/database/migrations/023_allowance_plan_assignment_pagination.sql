DROP INDEX recurring_allowances_assigned_plan_idx;
CREATE INDEX recurring_allowances_assigned_plan_idx
    ON recurring_allowances(assigned_plan_id, id) WHERE assigned_plan_id IS NOT NULL;

---- create above / drop below ----

DROP INDEX recurring_allowances_assigned_plan_idx;
CREATE INDEX recurring_allowances_assigned_plan_idx
    ON recurring_allowances(assigned_plan_id) WHERE assigned_plan_id IS NOT NULL;
