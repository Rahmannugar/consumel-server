CREATE TABLE allowance_plans (
 id uuid PRIMARY KEY,
 project_environment_id uuid NOT NULL REFERENCES project_environments(id),
 meter_id uuid NOT NULL REFERENCES meters(id),
 plan_key text NOT NULL CHECK (plan_key ~ '^[a-z][a-z0-9_-]{0,63}$'),
 name text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
 interval_unit text NOT NULL CHECK (interval_unit IN ('minute','hour','day','week','month','year')),
 interval_count integer NOT NULL CHECK (interval_count BETWEEN 1 AND 1000000),
 version bigint NOT NULL CHECK (version > 0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 updated_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 archived_at timestamptz,
 UNIQUE(project_environment_id,plan_key)
);
CREATE INDEX allowance_plans_list_idx ON allowance_plans(project_environment_id,created_at DESC,id DESC) WHERE archived_at IS NULL;
CREATE INDEX allowance_plans_meter_list_idx ON allowance_plans(project_environment_id,meter_id,created_at DESC,id DESC) WHERE archived_at IS NULL;
CREATE TABLE allowance_plan_revisions (
 plan_id uuid NOT NULL REFERENCES allowance_plans(id),
 version bigint NOT NULL CHECK(version > 0),
 name text NOT NULL,
 quantity bigint NOT NULL CHECK(quantity > 0),
 rollover_cap bigint NOT NULL CHECK(rollover_cap >= 0 AND rollover_cap <= 9223372036854775807-quantity),
 enabled boolean NOT NULL,
 source_type text NOT NULL CHECK(source_type IN ('api_key','dashboard_user')),
 source_id uuid NOT NULL,
 created_at timestamptz NOT NULL,
 PRIMARY KEY(plan_id,version)
);
CREATE INDEX allowance_plan_revisions_time_idx ON allowance_plan_revisions(plan_id,created_at,version);
ALTER TABLE recurring_allowances ADD COLUMN assigned_plan_id uuid REFERENCES allowance_plans(id);
CREATE INDEX recurring_allowances_assigned_plan_idx ON recurring_allowances(assigned_plan_id) WHERE assigned_plan_id IS NOT NULL;
ALTER TABLE allowance_revisions ADD COLUMN plan_id uuid REFERENCES allowance_plans(id),
 ADD COLUMN plan_version bigint,
 ADD CONSTRAINT allowance_revision_plan_version_fk FOREIGN KEY(plan_id,plan_version) REFERENCES allowance_plan_revisions(plan_id,version),
 ADD COLUMN source_kind text NOT NULL DEFAULT 'direct' CHECK(source_kind IN ('direct','plan','override'));
ALTER TABLE allowance_revisions ADD CONSTRAINT allowance_revision_plan_source CHECK((source_kind='plan')=(plan_id IS NOT NULL) AND (plan_id IS NULL)=(plan_version IS NULL));
CREATE INDEX allowance_revisions_plan_idx ON allowance_revisions(plan_id,allowance_id,effective_at,version) WHERE plan_id IS NOT NULL;
ALTER TABLE allowance_periods ADD COLUMN plan_id uuid, ADD COLUMN plan_version bigint,
 ADD CONSTRAINT allowance_period_plan_revision_fk FOREIGN KEY(plan_id,plan_version) REFERENCES allowance_plan_revisions(plan_id,version),
 ADD CONSTRAINT allowance_period_plan_pair CHECK ((plan_id IS NULL)=(plan_version IS NULL));
---- create above / drop below ----
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM allowance_plans) THEN RAISE EXCEPTION 'allowance plans require migration 022'; END IF;
END $$;
ALTER TABLE allowance_periods DROP CONSTRAINT allowance_period_plan_revision_fk,DROP CONSTRAINT allowance_period_plan_pair,DROP COLUMN plan_id,DROP COLUMN plan_version;
ALTER TABLE allowance_revisions DROP CONSTRAINT allowance_revision_plan_source,DROP CONSTRAINT allowance_revision_plan_version_fk,DROP COLUMN plan_id,DROP COLUMN plan_version,DROP COLUMN source_kind;
ALTER TABLE recurring_allowances DROP COLUMN assigned_plan_id;
DROP TABLE allowance_plan_revisions;
DROP TABLE allowance_plans;
