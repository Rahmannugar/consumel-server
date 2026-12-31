package openapi

type ReconciliationInvalid struct {
	Error ReconciliationInvalidError `json:"error" validate:"required"`
}

type ReconciliationInvalidError struct {
	Code    string `json:"code" validate:"required" enums:"invalid_request,invalid_reconciliation" example:"invalid_request"`
	Message string `json:"message" validate:"required" example:"Choose a valid usage event ID."`
}

type ReconciliationMissing struct {
	Error ReconciliationMissingError `json:"error" validate:"required"`
}

type ReconciliationMissingError struct {
	Code    string `json:"code" validate:"required" enums:"event_not_found,project_environment_not_found" example:"event_not_found"`
	Message string `json:"message" validate:"required" example:"This event is unavailable in this environment."`
}

type ReconciliationBlocked struct {
	Error ReconciliationBlockedError `json:"error" validate:"required"`
}

type ReconciliationBlockedError struct {
	Code    string `json:"code" validate:"required" enums:"reconciliation_denied,reconciliation_review_required,reconciliation_conflict,environment_inactive" example:"reconciliation_denied"`
	Message string `json:"message" validate:"required" example:"Denied usage cannot be reconciled."`
}

type ReconciliationFailed struct {
	Error ReconciliationFailedError `json:"error" validate:"required"`
}

type ReconciliationFailedError struct {
	Code    string `json:"code" validate:"required" enums:"reconciliation_failed" example:"reconciliation_failed"`
	Message string `json:"message" validate:"required" example:"Consumel could not process the reconciliation. Check its status before retrying."`
}

// @Summary Inspect reconciliation status for an accepted event.
// @Description An eligible event can be reconciled after a confirmed application failure. Reconciled events return the saved correction. For review_required, inspect reviewCode and the balance history before proceeding.
// @Tags Reconciliation
// @Param eventId path string true "The event ID returned by consume." format(uuid)
// @Success 200 {object} models.Reconciliation "Current eligibility or the recorded correction."
// @Failure 400 {object} ReconciliationInvalid "Invalid path parameters."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} ReconciliationMissing "The event or environment is unavailable."
// @Failure 409 {object} ReconciliationBlocked "Denied usage cannot be reconciled."
// @Failure 500 {object} ReconciliationFailed "Consumel could not process the request."
// @Security projectAPIKey
// @Router /v1/events/{eventId}/reconciliation [get]
func GetPublicReconciliation() {}

// @Summary Reconcile accepted usage after a failed application action.
// @Description The event ID identifies one correction. Retrying with the same trimmed reason returns the recorded result. A different reason conflicts. Reconciliation preserves original gross usage and creates no additional billable operation. If the response is lost, read the status before retrying.
// @Tags Reconciliation
// @Param eventId path string true "The event ID returned by consume." format(uuid)
// @Param request body models.ReconciliationRequest true "The application failure reason, 1 to 240 characters after trimming."
// @Success 200 {object} models.Reconciliation "The recorded correction."
// @Header 200 {string} Idempotency-Replayed "Present with the value true for a replay of a committed correction."
// @Failure 400 {object} ReconciliationInvalid "Invalid path parameters or request body."
// @Failure 401 {object} InvalidAPIKey "Authentication is required."
// @Failure 404 {object} ReconciliationMissing "The event or environment is unavailable."
// @Failure 409 {object} ReconciliationBlocked "Denied usage, a conflicting reason, or a balance requiring review prevents reconciliation."
// @Failure 500 {object} ReconciliationFailed "Consumel could not process the request."
// @Security projectAPIKey
// @Router /v1/events/{eventId}/reconciliation [put]
func PutPublicReconciliation() {}

// @Summary Inspect reconciliation status for an accepted event.
// @Description An eligible event can be reconciled after a confirmed application failure. Reconciled events return the saved correction. For review_required, inspect reviewCode and the balance history before proceeding.
// @Tags Dashboard Events
// @Param projectId path string true "The selected project ID." format(uuid)
// @Param environment path string true "The selected project environment." enums(sandbox, live)
// @Param eventId path string true "The event ID returned by consume." format(uuid)
// @Success 200 {object} models.Reconciliation "Current eligibility or the recorded correction."
// @Failure 400 {object} ReconciliationInvalid "Invalid path parameters."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} ReconciliationMissing "The event or environment is unavailable."
// @Failure 409 {object} ReconciliationBlocked "Denied usage cannot be reconciled. Live must be active."
// @Failure 500 {object} ReconciliationFailed "Consumel could not process the request."
// @Security productionCookieSession
// @Security localCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/events/{eventId}/reconciliation [get]
func GetDashboardReconciliation() {}

// @Summary Reconcile accepted usage after a failed application action.
// @Description The event ID identifies one correction. Retrying with the same trimmed reason returns the recorded result. A different reason conflicts. Reconciliation preserves original gross usage and creates no additional billable operation. If the response is lost, read the status before retrying.
// @Tags Dashboard Events
// @Param projectId path string true "The selected project ID." format(uuid)
// @Param environment path string true "The selected project environment." enums(sandbox, live)
// @Param eventId path string true "The event ID returned by consume." format(uuid)
// @Param request body models.ReconciliationRequest true "The application failure reason, 1 to 240 characters after trimming."
// @Success 200 {object} models.Reconciliation "The recorded correction."
// @Header 200 {string} Idempotency-Replayed "Present with the value true for a replay of a committed correction."
// @Failure 400 {object} ReconciliationInvalid "Invalid path parameters or request body."
// @Failure 401 {object} NotAuthenticated "Authentication is required."
// @Failure 404 {object} ReconciliationMissing "The event or environment is unavailable."
// @Failure 409 {object} ReconciliationBlocked "Denied usage, a conflicting reason, or a balance requiring review prevents reconciliation. Live must be active."
// @Failure 500 {object} ReconciliationFailed "Consumel could not process the request."
// @Security productionCookieSession
// @Security localCookieSession
// @Router /v1/projects/{projectId}/environments/{environment}/events/{eventId}/reconciliation [put]
func PutDashboardReconciliation() {}
