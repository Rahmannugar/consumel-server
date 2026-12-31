## Public integration API

### GET /v1/allowance-plans
Returns cursor-paginated active allowance plans, optionally filtered by meter.

### POST /v1/allowance-plans
Creates a reusable allowance plan for one active meter in the authenticated environment.

### GET /v1/allowance-plans/{planKey}
Returns one active reusable allowance plan and its latest version.

### GET /v1/allowance-plans/{planKey}/assignments
List customer associations blocking allowance plan archival.

### POST /v1/allowance-plans/{planKey}/assignments
Assigns a version-checked plan to up to 50 selected customers and reports each outcome without replacing existing policies.

### GET /v1/allowance-plans/{planKey}/segments
List active segments for the plan and their member counts.

### POST /v1/allowance-plans/{planKey}/segments
Create a named segment for the selected plan version.

### DELETE /v1/allowance-plans/{planKey}/segments/{segmentId}
Archive an empty segment using its current version.

### GET /v1/allowance-plans/{planKey}/segments/{segmentId}/members
List current members and whether the segment controls their allowance.

### PUT /v1/allowance-plans/{planKey}/segments/{segmentId}/members
Add or remove a customer using the current segment and plan versions.

### GET /v1/allowance-plans/{planKey}/revisions
List immutable allowance plan revisions from newest to oldest.

### PUT /v1/allowance-plans/{planKey}
Publishes version-checked allowance quantities, rollover, enabled state, or name changes for following customer renewals.

### DELETE /v1/allowance-plans/{planKey}
Archives a version-checked plan only when no retained association or current or pending inherited source uses it.

### PUT /v1/customers/{customerId}/balances/{meterKey}/allowance/source
Assigns or restores an inherited plan, switches plans, or detaches into copied direct settings at the next renewal.

### `GET /v1/customers/{customerId}/balances`
Returns the active meter balances for one customer in the project environment authenticated by the API key.

### `GET /v1/customers/{customerId}/balances/{meterKey}`
Returns one active customer and meter balance from the project environment authenticated by the API key.

### `GET /v1/customers/{customerId}/balances/{meterKey}/grants`
Returns cursor-paginated entitlement grants that compose one customer and meter balance in the project environment authenticated by the API key.

### `GET /v1/customers/{customerId}/balances/{meterKey}/history`
Returns cursor-paginated adjustments, allowance issuance, usage debits, and expirations for one customer and meter balance in the project environment authenticated by the API key.

### `GET /v1/customers/{customerId}/balances/{meterKey}/allowance`
Returns the current recurring allowance and its pending revision for the API key's environment.

### `PUT /v1/customers/{customerId}/balances/{meterKey}/allowance`
Creates a direct recurring allowance with a custom UTC interval or schedules a version-checked customer override for its next renewal.

### `GET /v1/customers/{customerId}/balances/{meterKey}/allowance/periods`
Returns cursor-paginated issuance periods with carry, recovery, and revision-source information.

### `POST /v1/balances`
Adds an idempotent, optionally expiring quantity to a customer and meter balance in the project environment authenticated by the API key.

### `PUT /v1/balances/{customerId}/{meterKey}`
Sets one customer and meter balance to an exact quantity in the project environment authenticated by the API key.

### `POST /v1/consume`
Atomically accepts usage for an active meter, persists the usage event and outbox record, and applies the meter type's balance behavior in the project environment authenticated by the API key.

### GET /v1/events/{eventId}/reconciliation
Returns reconciliation eligibility, a review reason, or the recorded correction for one accepted event in this environment.

### PUT /v1/events/{eventId}/reconciliation
Reconciles an accepted event once after the application action fails, preserving gross usage and adding no billable operation.

### `GET /v1/analytics`
Returns bounded hourly or daily usage analytics for the project environment authenticated by the API key, optionally scoped to one customer or meter.

## Dashboard application API

### GET /v1/projects/{projectId}/environments/{environment}/allowance-plans
Returns cursor-paginated active allowance plans, optionally filtered by meter.

### POST /v1/projects/{projectId}/environments/{environment}/allowance-plans
Creates a reusable allowance plan for one active meter in the authenticated environment.

### GET /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}
Returns one active reusable allowance plan and its latest version.

### GET /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/assignments
List customer associations blocking allowance plan archival.

### POST /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/assignments
Assigns a version-checked plan to up to 50 selected customers and reports each outcome without replacing existing policies.

### GET /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments
List active segments for the plan and their member counts.

### POST /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments
Create a named segment for the selected plan version.

### DELETE /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments/{segmentId}
Archive an empty segment using its current version.

### GET /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments/{segmentId}/members
List current members and whether the segment controls their allowance.

### PUT /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments/{segmentId}/members
Add or remove a customer using the current segment and plan versions.

### GET /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/revisions
List immutable allowance plan revisions from newest to oldest.

### PUT /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}
Publishes version-checked allowance quantities, rollover, enabled state, or name changes for following customer renewals.

### DELETE /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}
Archives a version-checked plan only when no retained association or current or pending inherited source uses it.

### PUT /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances/{meterKey}/allowance/source
Assigns or restores an inherited plan, switches plans, or detaches into copied direct settings at the next renewal.

### `GET /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances`
Returns the active meter balances for one customer from the signed-in project workspace.

### `GET /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances/{meterKey}`
Returns one active customer and meter balance from the signed-in project workspace.

### `GET /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances/{meterKey}/grants`
Returns cursor-paginated entitlement grants that compose one customer and meter balance from the signed-in project workspace.

### `GET /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances/{meterKey}/history`
Returns cursor-paginated adjustments, allowance issuance, usage debits, and expirations for one customer and meter balance from the signed-in project workspace.

### `GET /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances/{meterKey}/allowance`
Returns the current recurring allowance and its pending revision from the signed-in project workspace.

### `PUT /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances/{meterKey}/allowance`
Creates a direct recurring allowance with a custom UTC interval or schedules a version-checked customer override for its next renewal.

### `GET /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances/{meterKey}/allowance/periods`
Returns cursor-paginated issuance periods with carry, recovery, and revision-source information.

### `POST /v1/projects/{projectId}/environments/{environment}/balances`
Adds an idempotent, optionally expiring quantity to a customer and meter balance from the signed-in project workspace.

### `PUT /v1/projects/{projectId}/environments/{environment}/balances/{customerId}/{meterKey}`
Sets one customer and meter balance to an exact quantity from the signed-in project workspace.

### `GET /v1/projects/{projectId}/environments/{environment}/events`
Returns cursor-paginated accepted and denied usage operations for dashboard inspection, optionally scoped to one customer or meter.

### GET /v1/projects/{projectId}/environments/{environment}/events/{eventId}/reconciliation
Returns reconciliation eligibility, a review reason, or the recorded correction for one accepted event in this environment.

### PUT /v1/projects/{projectId}/environments/{environment}/events/{eventId}/reconciliation
Reconciles an accepted event once after the application action fails, preserving gross usage and adding no billable operation.

### `GET /v1/projects/{projectId}/environments/{environment}/events/stream`
Streams newly persisted usage operations to the signed-in project workspace with reconnect cursors.

### `GET /v1/projects/{projectId}/environments/{environment}/analytics`
Returns bounded hourly or daily usage analytics from the signed-in project workspace, optionally scoped to one customer or meter.
