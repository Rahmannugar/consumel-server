-- Balance locks serialize exact sets and accepted debits. Transaction start
-- timestamps cannot establish their order when one writer waits for another.
ALTER TABLE balances ADD COLUMN reset_version bigint NOT NULL DEFAULT 0;
ALTER TABLE consumption_operations ADD COLUMN reset_version bigint NOT NULL DEFAULT 0;

-- Existing debits with ambiguous ordering must be reviewed.
UPDATE balances b SET reset_version = 1 WHERE EXISTS (
    SELECT FROM balance_operations o WHERE o.balance_id=b.id AND o.operation_type='set'
);

CREATE TABLE consumption_reconciliations (
    id uuid PRIMARY KEY,
    operation_id uuid NOT NULL UNIQUE REFERENCES consumption_operations(id),
    balance_id uuid REFERENCES balances(id),
    restored_quantity bigint NOT NULL CHECK (restored_quantity >= 0),
    expired_quantity bigint NOT NULL CHECK (expired_quantity >= 0),
    unfunded_quantity bigint NOT NULL CHECK (unfunded_quantity >= 0),
    resulting_quantity bigint CHECK (resulting_quantity >= 0),
    reason text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 240),
    source_type text NOT NULL CHECK (source_type IN ('dashboard_user','api_key')),
    source_id uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT consumption_entitlement_time(),
    CHECK ((balance_id IS NULL) = (resulting_quantity IS NULL)),
    CHECK ((balance_id IS NULL) = (restored_quantity + expired_quantity = 0))
);

CREATE INDEX consumption_reconciliations_activity_idx
    ON consumption_reconciliations(balance_id, created_at DESC, id DESC)
    WHERE balance_id IS NOT NULL;

---- create above / drop below ----

DROP TABLE consumption_reconciliations;
ALTER TABLE consumption_operations DROP COLUMN reset_version;
ALTER TABLE balances DROP COLUMN reset_version;
