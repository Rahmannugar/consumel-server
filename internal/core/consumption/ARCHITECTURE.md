# Consumption Architecture

Consumption owns customer-and-meter grant balances, recurring customer
allowances, synchronous usage decisions, and their history and analytics.
Each balance is isolated by project environment, customer, and meter, with
foreign keys enforcing those relationships and nonnegative bigint quantities.

## Grant ledger and atomic consumption

Durable grant lots are authoritative; the available balance is their active
projection. Expired lots remain historical but cannot be spent. Consumption and
exact reductions allocate the earliest-expiring lots first, using never-expiring
lots last. Allocation records explain which grants funded a debit.

The balance row serializes additions, exact adjustments, usage debits, and
allowance renewal. Additions and Consume use environment-scoped UUIDv7
idempotency keys: identical retries return the original result, while changed
requests conflict. The claim, mutation, result, and applicable outbox event
commit together.

Prepaid consumption requires sufficient balance. Postpaid consumption needs no
balance; hybrid consumption debits available units and accepts the remainder.
Accepted and denied decisions are durable, and only accepted Live operations
are billable. Providers, publication, and analytics stay outside the transaction.

## Reconciliation

A read-only snapshot previews a full correction. The write locks the scoped
operation and checks its unique receipt before locking the balance. Each exact
set advances a version under that lock. A debit captures the version so a later
set can be detected even if transaction start times are out of order. Migration
028 treats pre-existing debits on previously reset balances conservatively.

After applying due renewals, the transaction restores only unexpired original
allocations, updates the projection and writes the receipt and
`usage.reconciled.v1` together. Unverifiable allocations, a reset or overflow
block restoration. A repeated reason returns the stored outcome. The original
usage decision, gross totals and billable flag remain unchanged.

## Recurring customer allowances

Each balance may have one policy. Schedules use a count of UTC minutes, hours, days, weeks, months, or years,
with a one-minute minimum. Minutes through weeks are elapsed time; months and
years preserve the calendar anchor and clamp shorter months without drifting.
Versioned revisions retain actor/source and take effect at the next renewal.
A changed interval is anchored to that renewal; unchanged intervals retain their
anchor. Existing monthly policies and omitted schedule fields retain the
one-month default.
A zero cap resets policy-issued units; a positive cap bounds unused units carried
in addition to the new grant. Manual grants retain independent expiration rules.

Renewal commits the period, grant, projection, next due date, and outbox event
under the balance lock. Period identity prevents duplicate issuance across
workers and request recovery. The entitlement clock is captured after locking,
so waiters cannot spend expired units already carried into another period.

Scheduled renewal claims carry a unique ID and use the retry time as a
renewable deadline. An expired claim cannot advance the period or schedule
another retry. Failed advancement rolls back issuance in the same transaction.
Consume and balance mutations also reconcile due periods without depending
on worker availability.
Missed-period recovery calculates capped carry without an outage-sized loop and
makes only the current period spendable. Failures roll back issuance together;
exact reductions remain a recovery path when pending issuance would overflow.
Period history retains the applied revision, carry, and skipped-period count.

Reusable allowance plans are environment-scoped and own one immutable meter,
key, and UTC recurrence interval. Immutable plan revisions carry quantities,
rollover, enabled state, name, publication time, and actor. Customer revisions
select an inherited plan or explicit direct/override settings. Direct writes
retain the plan association for restoration; detaching copies the latest
chosen settings and clears the association. Switching intervals uses a new plan
and begins at the next renewal without changing the current grant.

Plan readers take shared row locks after the balance lock; plan editors and
archive take the plan write lock without locking balances. Publication time is
captured after locking. Logical period boundaries select the applicable plan
revision; first assignment snapshots a minimum selected version. Recovery folds
untouched periods by revision transitions rather than elapsed periods. Period
history records the actual plan revision and actor. Archived history stays
readable by key. Assignment reads and archival share the same query for
retained associations and current or pending inherited sources. Archive checks
for blockers under the plan write lock and keeps the key reserved. Reusing
historical settings publishes a new revision through the normal version check.

Bulk assignment validates the selection first, then locks and commits each
customer independently. Under the balance and plan locks it checks the plan
version and protects existing policies. Replays report customers already
following the plan without creating another period.

A named segment belongs to a plan. A membership records the allowance version
it created. Only one membership may be active for a balance. Changes check the
segment and plan versions and commit membership and allowance revisions
together. Leaving schedules a disabled direct revision for the next renewal
only if the joining revision still owns the policy. Rejoining can replace that
specific stop. Any intervening customer edit takes precedence. Active segments
block plan archival until their members leave and the segments are archived.

V1 recurring schedules use UTC only. Subscription-period alignment and
organization billing periods remain separate work.
Consumel organization-plan operation allowances belong to organization billing.

## Reads and operational visibility

Normal reads exclude archived meter configurations. PostgreSQL supplies
cursor-paginated grant, balance, period, and usage history. Redis Streams supplies
usage notifications; SSE reloads authoritative operations and reconnection
refreshes REST history so stream retention cannot erase durable history.

Bounded analytics aggregate finalized PostgreSQL operations by UTC hour or day,
optionally scoped to a customer or meter. Aggregation stays outside Consume;
future durable rollups must preserve the authoritative contract and support
replay and backfill before replacing direct reads.
