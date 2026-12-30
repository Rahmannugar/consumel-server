package openapi

import "time"

type AllowancePlan struct {
	ID            string    `json:"id" validate:"required" format:"uuid" example:"019a5db9-3e67-7000-8000-000000000002"`
	Key           string    `json:"key" validate:"required" example:"basic"`
	Name          string    `json:"name" validate:"required" example:"Basic allowance"`
	MeterKey      string    `json:"meterKey" validate:"required" example:"api_calls"`
	IntervalUnit  string    `json:"intervalUnit" validate:"required" enums:"minute,hour,day,week,month,year" example:"month"`
	IntervalCount int32     `json:"intervalCount" validate:"required" example:"1"`
	Quantity      int64     `json:"quantity" validate:"required" example:"1000"`
	RolloverCap   int64     `json:"rolloverCap" validate:"required" example:"2000"`
	Enabled       bool      `json:"enabled" validate:"required" example:"true"`
	Version       int64     `json:"version" validate:"required" example:"2"`
	CreatedAt     time.Time `json:"createdAt" validate:"required" format:"date-time" example:"2026-12-01T09:00:00Z"`
	UpdatedAt     time.Time `json:"updatedAt" validate:"required" format:"date-time" example:"2026-12-02T10:00:00Z"`
}
type AllowancePlans struct {
	Plans      []AllowancePlan `json:"plans" validate:"required"`
	NextCursor *string         `json:"nextCursor" validate:"required" example:"MTc5NjIwMjAwMDAwMDAwMDAwMC4wMTlhNWRiOS0zZTY3LTcwMDAtODAwMC0wMDAwMDAwMDAwMDI"`
}

// @description Possible codes: invalid_allowance_plan, invalid_request, invalid_cursor.
type AllowancePlanInvalid struct {
	Error AllowancePlanInvalidError `json:"error" validate:"required"`
}
type AllowancePlanInvalidError struct {
	Code    string `json:"code" validate:"required" example:"invalid_allowance_plan"`
	Message string `json:"message" validate:"required" example:"Use a unique lowercase key, a name, a supported interval, positive quantity, and nonnegative rollover cap."`
}

// @description Possible codes: allowance_plan_not_found, balance_subject_not_found, project_environment_not_found.
type AllowancePlanMissing struct {
	Error AllowancePlanMissingError `json:"error" validate:"required"`
}
type AllowancePlanMissingError struct {
	Code    string `json:"code" validate:"required" example:"allowance_plan_not_found"`
	Message string `json:"message" validate:"required" example:"Choose an active allowance plan in this environment."`
}

// @description Possible codes: allowance_plan_version_conflict, allowance_plan_in_use, environment_inactive.
type AllowancePlanConflict struct {
	Error AllowancePlanConflictError `json:"error" validate:"required"`
}
type AllowancePlanConflictError struct {
	Code    string `json:"code" validate:"required" example:"allowance_plan_in_use"`
	Message string `json:"message" validate:"required" example:"Archive empty segments, detach or switch customers and wait for pending changes before archiving this plan."`
}

// @Summary List reusable allowance plans for an environment.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param meterKey query string false "Filter by an active meter key."
// @Param cursor query string false "The cursor from the previous response."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} AllowancePlans "Allowance plan configuration."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security projectAPIKey
// @Router /v1/allowance-plans [get]
func ListPublicAllowancePlans() {}

// @Summary Create a reusable allowance plan for one active meter.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param request body models.AllowancePlanCreateRequest true "Allowance plan configuration."
// @Success 200 {object} AllowancePlan "Allowance plan configuration."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security projectAPIKey
// @Router /v1/allowance-plans [post]
func CreatePublicAllowancePlan() {}

// @Summary Read one reusable allowance plan.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Success 200 {object} AllowancePlan "Allowance plan configuration."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey} [get]
func GetPublicAllowancePlan() {}

// @Summary Publish the next version of an allowance plan.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param request body models.AllowancePlanUpdateRequest true "Allowance plan configuration."
// @Success 200 {object} AllowancePlan "Allowance plan configuration."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey} [put]
func UpdatePublicAllowancePlan() {}

// @Summary Archive an unused allowance plan.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param version query int true "The latest plan version." minimum(1)
// @Success 204 "The unused plan was archived."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey} [delete]
func ArchivePublicAllowancePlan() {}

// @Summary Assign, restore, switch, or detach an inherited allowance plan.
// @Description A planKey follows that plan; assigning the same plan restores inheritance after an explicit override. A null or omitted planKey detaches, copying the latest pending customer settings or effective inherited settings. StartsAt is immutable; version zero creates, later writes require the latest customer allowance version. Existing changes take effect next renewal. A new assignment receives the full current period using at least the selected plan version without retrospective issuance. Direct allowance writes retain the assigned plan as an override.
// @Tags Allowances
// @Param customerId path string true "The integrating application customer identifier."
// @Param meterKey path string true "The active meter key."
// @Param request body models.AllowanceSourceRequest true "The selected plan key, or null to detach."
// @Success 200 {object} RecurringAllowance "Current and pending allowance sources."
// @Failure 400 {object} AllowanceInvalid "Invalid allowance, plan key, or subject."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The selected active plan or resource is unavailable."
// @Failure 409 {object} AllowanceConflict "A stale customer version, immutable start change, inactive environment, or quantity overflow prevents assignment."
// @Failure 500 {object} BalanceFailed "The allowance source could not be changed."
// @Security projectAPIKey
// @Router /v1/customers/{customerId}/balances/{meterKey}/allowance/source [put]
func PutPublicAllowanceSource() {}

// @Summary List reusable allowance plans for an environment.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param meterKey query string false "Filter by an active meter key."
// @Param cursor query string false "The cursor from the previous response."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} AllowancePlans "Allowance plan configuration."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans [get]
func ListDashboardAllowancePlans() {}

// @Summary Create a reusable allowance plan for one active meter.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param request body models.AllowancePlanCreateRequest true "Allowance plan configuration."
// @Success 200 {object} AllowancePlan "Allowance plan configuration."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans [post]
func CreateDashboardAllowancePlan() {}

// @Summary Read one reusable allowance plan.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Success 200 {object} AllowancePlan "Allowance plan configuration."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey} [get]
func GetDashboardAllowancePlan() {}

// @Summary Publish the next version of an allowance plan.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param request body models.AllowancePlanUpdateRequest true "Allowance plan configuration."
// @Success 200 {object} AllowancePlan "Allowance plan configuration."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey} [put]
func UpdateDashboardAllowancePlan() {}

// @Summary Archive an unused allowance plan.
// @Description Plans do not charge customers. The meter, key, and recurrence interval are immutable. Quantity, rollover cap, enabled state, and name edits publish an immutable version and apply at each following customer renewal, preserving the current grant and explicit overrides. Keys remain reserved after archive. Archive rejects retained associations and current or pending inherited sources.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param version query int true "The latest plan version." minimum(1)
// @Success 204 "The unused plan was archived."
// @Failure 400 {object} AllowancePlanInvalid "Invalid plan, cursor, or limit."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible resource was not found."
// @Failure 409 {object} AllowancePlanConflict "A stale revision, reserved key, active binding, or inactive environment prevents the change."
// @Failure 500 {object} BalanceFailed "The allowance plan operation failed."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey} [delete]
func ArchiveDashboardAllowancePlan() {}

// @Summary Assign, restore, switch, or detach an inherited allowance plan.
// @Description A planKey follows that plan; assigning the same plan restores inheritance after an explicit override. A null or omitted planKey detaches, copying the latest pending customer settings or effective inherited settings. StartsAt is immutable; version zero creates, later writes require the latest customer allowance version. Existing changes take effect next renewal. A new assignment receives the full current period using at least the selected plan version without retrospective issuance. Direct allowance writes retain the assigned plan as an override.
// @Tags Allowances
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param customerId path string true "The integrating application customer identifier."
// @Param meterKey path string true "The active meter key."
// @Param request body models.AllowanceSourceRequest true "The selected plan key, or null to detach."
// @Success 200 {object} RecurringAllowance "Current and pending allowance sources."
// @Failure 400 {object} AllowanceInvalid "Invalid allowance, plan key, or subject."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The selected active plan or resource is unavailable."
// @Failure 409 {object} AllowanceConflict "A stale customer version, immutable start change, inactive environment, or quantity overflow prevents assignment."
// @Failure 500 {object} BalanceFailed "The allowance source could not be changed."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/customers/{customerId}/balances/{meterKey}/allowance/source [put]
func PutDashboardAllowanceSource() {}

// @description Possible codes: invalid_cursor, invalid_limit, invalid_request.
type AllowancePlanAuditInvalid struct {
	Error AllowancePlanAuditInvalidError `json:"error" validate:"required"`
}

type AllowancePlanAuditInvalidError struct {
	Code    string `json:"code" validate:"required" example:"invalid_cursor"`
	Message string `json:"message" validate:"required" example:"Use the next cursor returned for this allowance plan view."`
}

// @Summary List customer associations blocking allowance plan archival.
// @Description Each customer can have multiple reasons. Retained means the plan is still associated with the allowance, which can include an override. Current and pending mean the current or next scheduled allowance revision inherits from this plan. The pending timestamp is present only when the next revision inherits this plan.
// @Tags Allowance plans
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param cursor query string false "The next cursor returned by this view."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} models.AllowancePlanAssignments "List customer associations blocking allowance plan archival."
// @Failure 400 {object} AllowancePlanAuditInvalid "The cursor or page size is invalid."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The plan or accessible environment was not found."
// @Failure 500 {object} BalanceFailed "The allowance plan view could not be loaded."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey}/assignments [get]
func ListPublicAllowancePlanAssignments() {}

// @Summary List immutable allowance plan revisions from newest to oldest.
// @Description Each revision records its settings, publication time and actor. History remains readable by key after archival. Reusing an earlier configuration uses the normal update operation to publish a new revision.
// @Tags Allowance plans
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param cursor query string false "The next cursor returned by this view."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} models.AllowancePlanRevisionPage "List immutable allowance plan revisions from newest to oldest."
// @Failure 400 {object} AllowancePlanAuditInvalid "The cursor or page size is invalid."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The plan or accessible environment was not found."
// @Failure 500 {object} BalanceFailed "The allowance plan view could not be loaded."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey}/revisions [get]
func ListPublicAllowancePlanRevisions() {}

// @Summary List customer associations blocking allowance plan archival.
// @Description Each customer can have multiple reasons. Retained means the plan is still associated with the allowance, which can include an override. Current and pending mean the current or next scheduled allowance revision inherits from this plan. The pending timestamp is present only when the next revision inherits this plan.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param cursor query string false "The next cursor returned by this view."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} models.AllowancePlanAssignments "List customer associations blocking allowance plan archival."
// @Failure 400 {object} AllowancePlanAuditInvalid "The path, cursor, or page size is invalid."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The plan or accessible environment was not found."
// @Failure 409 {object} AllowancePlanConflict "The environment is inactive."
// @Failure 500 {object} BalanceFailed "The allowance plan view could not be loaded."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/assignments [get]
func ListDashboardAllowancePlanAssignments() {}

// @Summary List immutable allowance plan revisions from newest to oldest.
// @Description Each revision records its settings, publication time and actor. History remains readable by key after archival. Reusing an earlier configuration uses the normal update operation to publish a new revision.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param cursor query string false "The next cursor returned by this view."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} models.AllowancePlanRevisionPage "List immutable allowance plan revisions from newest to oldest."
// @Failure 400 {object} AllowancePlanAuditInvalid "The path, cursor, or page size is invalid."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} AllowancePlanMissing "The plan or accessible environment was not found."
// @Failure 409 {object} AllowancePlanConflict "The environment is inactive."
// @Failure 500 {object} BalanceFailed "The allowance plan view could not be loaded."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/revisions [get]
func ListDashboardAllowancePlanRevisions() {}

// @description Possible codes: invalid_allowance_batch, invalid_request.
type AllowanceBatchInvalid struct {
	Error AllowanceBatchInvalidError `json:"error" validate:"required"`
}

type AllowanceBatchInvalidError struct {
	Code    string `json:"code" validate:"required" example:"invalid_allowance_batch"`
	Message string `json:"message" validate:"required" example:"Choose a valid plan, its current version, 1 to 50 distinct customer IDs, and a UTC start time at minute precision."`
}

// @description Possible codes: allowance_plan_version_conflict, environment_inactive.
type AllowanceBatchConflict struct {
	Error AllowanceBatchConflictError `json:"error" validate:"required"`
}

type AllowanceBatchConflictError struct {
	Code    string `json:"code" validate:"required" example:"allowance_plan_version_conflict"`
	Message string `json:"message" validate:"required" example:"Reload the allowance plan and review its latest settings before assigning customers."`
}

// @Summary Assign a plan to selected customers.
// @Description Supply the current plan version, a shared UTC start time at minute precision and 1 to 50 distinct customer IDs of up to 255 characters each. Customers commit independently and results follow the input order. Repeating an assignment to the same plan does not issue a second grant. Direct policies, overrides and other plans are protected. Review conflicts before resubmitting and retry temporary failures using the affected IDs.
// @Tags Allowance plans
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param request body models.AllowanceBatchRequest true "Customer IDs, UTC start time and expected plan version."
// @Success 200 {object} models.AllowanceBatchResult "A result for each requested customer, including any partial failures."
// @Failure 400 {object} AllowanceBatchInvalid "Invalid plan key, customer IDs, start time, version or JSON."
// @Failure 401 {object} InvalidAPIKey "An active project API key is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan was not found in this environment."
// @Failure 409 {object} AllowanceBatchConflict "The selected plan version is stale."
// @Failure 500 {object} BalanceFailed "Processing failed. Some assignments may have committed. Resubmit the same request to reconcile the results."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey}/assignments [post]
func AssignPublicAllowancePlanBatch() {}

// @Summary Assign a plan to selected customers.
// @Description Supply the current plan version, a shared UTC start time at minute precision and 1 to 50 distinct customer IDs of up to 255 characters each. Customers commit independently and results follow the input order. Repeating an assignment to the same plan does not issue a second grant. Direct policies, overrides and other plans are protected. Review conflicts before resubmitting and retry temporary failures using the affected IDs.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "The durable lowercase allowance plan key."
// @Param request body models.AllowanceBatchRequest true "Customer IDs, UTC start time and expected plan version."
// @Success 200 {object} models.AllowanceBatchResult "A result for each requested customer, including any partial failures."
// @Failure 400 {object} AllowanceBatchInvalid "Invalid project, environment, plan key, customer IDs, start time, version or JSON."
// @Failure 401 {object} NotAuthenticated "A dashboard session is required."
// @Failure 404 {object} AllowancePlanMissing "The active plan or accessible environment was not found."
// @Failure 409 {object} AllowanceBatchConflict "The selected plan version is stale or the environment is inactive."
// @Failure 500 {object} BalanceFailed "Processing failed. Some assignments may have committed. Resubmit the same request to reconcile the results."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/assignments [post]
func AssignDashboardAllowancePlanBatch() {}

// @description Segment requests can fail with invalid_segment, invalid_request, invalid_cursor or invalid_limit.
type SegmentInvalid struct {
	Error SegmentInvalidDetail `json:"error" validate:"required"`
}
type SegmentInvalidDetail struct {
	Code    string `json:"code" validate:"required" example:"invalid_segment"`
	Message string `json:"message" validate:"required" example:"Check the segment name, customer ID, action and versions."`
}

// @description Possible codes include segment_conflict, allowance_plan_version_conflict and environment_inactive.
type SegmentConflict struct {
	Error SegmentConflictDetail `json:"error" validate:"required"`
}
type SegmentConflictDetail struct {
	Code    string `json:"code" validate:"required" example:"segment_conflict"`
	Message string `json:"message" validate:"required" example:"Refresh the segment. Use a unique name, add only customers without an existing allowance and remove all members before archiving."`
}

// @description Possible codes include segment_not_found, allowance_plan_not_found, balance_subject_not_found and project_environment_not_found.
type SegmentMissing struct {
	Error SegmentMissingDetail `json:"error" validate:"required"`
}
type SegmentMissingDetail struct {
	Code    string `json:"code" validate:"required" example:"segment_not_found"`
	Message string `json:"message" validate:"required" example:"Choose an active segment and a current member."`
}

// @Summary List active segments for the plan and their member counts.
// @Description Results are ordered by segment ID.
// @Tags Allowance plans
// @Param planKey path string true "Active allowance plan key."
// @Param cursor query string false "Next cursor from the previous page."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} models.SegmentPage "Segment data."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} InvalidAPIKey "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey}/segments [get]
func PublicListSegments() {}

// @Summary Create a named segment for the selected plan version.
// @Description Use a unique name within this plan. An active segment blocks plan archival even when empty.
// @Tags Allowance plans
// @Param planKey path string true "Active allowance plan key."
// @Param request body models.SegmentCreate true "Use a unique name within this plan. An active segment blocks plan archival even when empty."
// @Success 200 {object} models.Segment "Segment data."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} InvalidAPIKey "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey}/segments [post]
func PublicCreateSegment() {}

// @Summary Archive an empty segment using its current version.
// @Description Remove all members first. Historical membership records are retained.
// @Tags Allowance plans
// @Param planKey path string true "Active allowance plan key."
// @Param segmentId path string true "Segment UUID from the plan segment list."
// @Param version query int true "Current segment version." minimum(1)
// @Success 204 "Empty segment archived."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} InvalidAPIKey "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey}/segments/{segmentId} [delete]
func PublicArchiveSegment() {}

// @Summary List current members and whether the segment controls their allowance.
// @Description A subsequent customer edit takes precedence over the segment.
// @Tags Allowance plans
// @Param planKey path string true "Active allowance plan key."
// @Param segmentId path string true "Segment UUID from the plan segment list."
// @Param cursor query string false "Next cursor from the previous page."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} models.MemberPage "Segment data."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} InvalidAPIKey "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey}/segments/{segmentId}/members [get]
func PublicListMembers() {}

// @Summary Add or remove a customer using the current segment and plan versions.
// @Description Join starts a new allowance at the current UTC minute or resumes a previously stopped segment allowance at renewal. Existing customer settings are protected. Leave stops segment issuance at renewal unless a later customer edit owns the policy. Reload members and versions after a conflict or uncertain response.
// @Tags Allowance plans
// @Param planKey path string true "Active allowance plan key."
// @Param segmentId path string true "Segment UUID from the plan segment list."
// @Param request body models.MembershipChange true "Join starts a new allowance at the current UTC minute or resumes a previously stopped segment allowance at renewal. Existing customer settings are protected. Leave stops segment issuance at renewal unless a later customer edit owns the policy. Reload members and versions after a conflict or uncertain response."
// @Success 200 {object} models.Segment "Segment data."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} InvalidAPIKey "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security projectAPIKey
// @Router /v1/allowance-plans/{planKey}/segments/{segmentId}/members [put]
func PublicChangeMembership() {}

// @Summary List active segments for the plan and their member counts.
// @Description Results are ordered by segment ID.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "Active allowance plan key."
// @Param cursor query string false "Next cursor from the previous page."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} models.SegmentPage "Segment data."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} NotAuthenticated "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments [get]
func DashboardListSegments() {}

// @Summary Create a named segment for the selected plan version.
// @Description Use a unique name within this plan. An active segment blocks plan archival even when empty.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "Active allowance plan key."
// @Param request body models.SegmentCreate true "Use a unique name within this plan. An active segment blocks plan archival even when empty."
// @Success 200 {object} models.Segment "Segment data."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} NotAuthenticated "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments [post]
func DashboardCreateSegment() {}

// @Summary Archive an empty segment using its current version.
// @Description Remove all members first. Historical membership records are retained.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "Active allowance plan key."
// @Param segmentId path string true "Segment UUID from the plan segment list."
// @Param version query int true "Current segment version." minimum(1)
// @Success 204 "Empty segment archived."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} NotAuthenticated "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments/{segmentId} [delete]
func DashboardArchiveSegment() {}

// @Summary List current members and whether the segment controls their allowance.
// @Description A subsequent customer edit takes precedence over the segment.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "Active allowance plan key."
// @Param segmentId path string true "Segment UUID from the plan segment list."
// @Param cursor query string false "Next cursor from the previous page."
// @Param limit query int false "Page size." minimum(1) maximum(100) default(20)
// @Success 200 {object} models.MemberPage "Segment data."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} NotAuthenticated "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments/{segmentId}/members [get]
func DashboardListMembers() {}

// @Summary Add or remove a customer using the current segment and plan versions.
// @Description Join starts a new allowance at the current UTC minute or resumes a previously stopped segment allowance at renewal. Existing customer settings are protected. Leave stops segment issuance at renewal unless a later customer edit owns the policy. Reload members and versions after a conflict or uncertain response.
// @Tags Allowance plans
// @Param projectId path string true "The immutable project ID."
// @Param environment path string true "Sandbox or Live." Enums(sandbox,live)
// @Param planKey path string true "Active allowance plan key."
// @Param segmentId path string true "Segment UUID from the plan segment list."
// @Param request body models.MembershipChange true "Join starts a new allowance at the current UTC minute or resumes a previously stopped segment allowance at renewal. Existing customer settings are protected. Leave stops segment issuance at renewal unless a later customer edit owns the policy. Reload members and versions after a conflict or uncertain response."
// @Success 200 {object} models.Segment "Segment data."
// @Failure 400 {object} SegmentInvalid "Invalid segment parameters."
// @Failure 401 {object} NotAuthenticated "Authentication required."
// @Failure 404 {object} SegmentMissing "The resource was not found in this environment."
// @Failure 409 {object} SegmentConflict "Reload the plan and check membership and customer settings."
// @Failure 500 {object} BalanceFailed "Unable to complete the segment request."
// @Security localCookieSession
// @Security productionCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/allowance-plans/{planKey}/segments/{segmentId}/members [put]
func DashboardChangeMembership() {}
