# Worker inspection

The worker executable provides one-shot commands for trusted operators with
access to the worker runtime and its database credentials. This is a
platform-wide view. Keep this access separate from tenant sessions, project
keys and customer roles.

Inspection reads each responsibility's existing PostgreSQL state using the
database clock. Lists are bounded snapshots. Exact lookups can include
retained terminal rows. The report excludes claim tokens, message bodies,
addresses, raw provider errors and credentials. Cleanup runs in a bounded
transaction and uses its existing job telemetry.

Only email supports a manual dispatch repair. The delivery row serializes
repairs with claims and retries. A second statement checks for a pending or
recently published outbox event after the lock is acquired. A successful
repair adds an event for the same delivery and preserves its attempt count,
encrypted request and idempotency key. The regular consumer decides whether
to send. Publication and renewal already rescan durable work automatically.
