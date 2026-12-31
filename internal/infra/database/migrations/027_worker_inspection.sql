CREATE INDEX email_deliveries_inspection_idx ON email_deliveries (updated_at, id)
    WHERE status IN ('pending', 'retrying', 'processing', 'failed');

CREATE INDEX outbox_email_dispatch_idx ON outbox_events (aggregate_id, occurred_at DESC)
    WHERE aggregate_type = 'email_delivery' AND event_type = 'email.delivery.queued.v1';

---- create above / drop below ----

DROP INDEX outbox_email_dispatch_idx;
DROP INDEX email_deliveries_inspection_idx;
