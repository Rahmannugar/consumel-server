ALTER TABLE email_deliveries ADD COLUMN processing_heartbeat_at timestamptz;

CREATE INDEX outbox_events_retention_idx ON outbox_events (published_at, id)
    WHERE published_at IS NOT NULL;

CREATE INDEX email_deliveries_retention_idx ON email_deliveries (updated_at, id)
    WHERE status IN ('delivered', 'failed', 'expired');

---- create above / drop below ----

DROP INDEX email_deliveries_retention_idx;
DROP INDEX outbox_events_retention_idx;
ALTER TABLE email_deliveries DROP COLUMN processing_heartbeat_at;
