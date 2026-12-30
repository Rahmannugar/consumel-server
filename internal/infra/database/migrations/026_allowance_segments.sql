CREATE TABLE allowance_segments (
 id uuid PRIMARY KEY,
 plan_id uuid NOT NULL REFERENCES allowance_plans(id),
 name text NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
 version bigint NOT NULL DEFAULT 1 CHECK(version>0),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 archived_at timestamptz
);
CREATE UNIQUE INDEX allowance_segment_names ON allowance_segments(plan_id,lower(name)) WHERE archived_at IS NULL;
CREATE INDEX allowance_segment_list ON allowance_segments(plan_id,id) WHERE archived_at IS NULL;

CREATE TABLE allowance_segment_memberships (
 id uuid PRIMARY KEY,
 segment_id uuid NOT NULL REFERENCES allowance_segments(id),
 allowance_id uuid NOT NULL REFERENCES recurring_allowances(id),
 joined_version bigint NOT NULL,
 joined_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 joined_by uuid NOT NULL,
 joined_source text NOT NULL,
 removed_at timestamptz,
 removed_by uuid,
 removed_source text,
 stopped_version bigint,
 FOREIGN KEY(allowance_id,joined_version) REFERENCES allowance_revisions(allowance_id,version),
 FOREIGN KEY(allowance_id,stopped_version) REFERENCES allowance_revisions(allowance_id,version)
);
CREATE UNIQUE INDEX allowance_segment_active ON allowance_segment_memberships(allowance_id) WHERE removed_at IS NULL;
CREATE INDEX allowance_segment_members ON allowance_segment_memberships(segment_id,id) WHERE removed_at IS NULL;
CREATE INDEX allowance_segment_stopped ON allowance_segment_memberships(allowance_id,stopped_version) WHERE stopped_version IS NOT NULL;
---- create above / drop below ----
DROP TABLE allowance_segment_memberships;
DROP TABLE allowance_segments;
