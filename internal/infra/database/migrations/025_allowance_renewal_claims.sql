-- While claimed, retry_at is the deadline for the next renewal heartbeat.
ALTER TABLE recurring_allowances ADD COLUMN renewal_claim_id uuid;
---- create above / drop below ----
ALTER TABLE recurring_allowances DROP COLUMN renewal_claim_id;
