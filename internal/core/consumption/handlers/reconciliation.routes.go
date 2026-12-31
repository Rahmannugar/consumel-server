package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	auth "github.com/Rahmannugar/consumel-server/internal/authentication/handlers"
	"github.com/Rahmannugar/consumel-server/internal/common/httpresponse"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type ReconciliationService interface {
	Get(context.Context, uuid.UUID, uuid.UUID) (models.Reconciliation, error)
	Reconcile(context.Context, uuid.UUID, uuid.UUID, models.BalanceMutationSource, models.ReconciliationRequest) (models.Reconciliation, bool, error)
}

func RegisterReconciliationRoutes(router gin.IRouter, keys auth.APIKeyAuthenticator, resolver auth.TenantResolver, authorizer ProjectEnvironmentAuthorizer, service ReconciliationService, logger *slog.Logger) {
	h := reconciliationHandler{boundary: &Handler{resolver: resolver, authorizer: authorizer, logger: logger}, service: service}
	public := router.Group("/v1/events", auth.RequireProjectAPIKey(keys, logger))
	dashboard := router.Group("/v1/projects/:projectID/environments/:environment/events", balanceDashboardPathParameters())
	for _, group := range []*gin.RouterGroup{public, dashboard} {
		group.GET("/:eventID/reconciliation", balanceTelemetry("reconciliation.get", "reconciliation.loaded", "Reconciliation status loaded"), h.handle)
		group.PUT("/:eventID/reconciliation", balanceTelemetry("reconciliation.put", "reconciliation.recorded", "Usage reconciliation returned"), h.handle)
	}
}

type reconciliationHandler struct {
	boundary *Handler
	service  ReconciliationService
}

func (h reconciliationHandler) handle(c *gin.Context) {
	w, r := c.Writer, c.Request
	env, source, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	eventID, err := uuid.Parse(c.Param("eventID"))
	if err != nil || eventID == uuid.Nil {
		_ = httpresponse.WriteError(w, http.StatusBadRequest, "invalid_request", "Choose a valid usage event ID.")
		return
	}
	var result models.Reconciliation
	if r.Method == http.MethodPut {
		var input models.ReconciliationRequest
		if !decodeBoundedRequest(w, r, &input, maximumBalanceRequestBytes, "Send one JSON object with a reconciliation reason.") {
			return
		}
		var replayed bool
		result, replayed, err = h.service.Reconcile(r.Context(), env, eventID, source, input)
		if err == nil && replayed {
			w.Header().Set(idempotencyReplayHeader, "true")
		}
	} else {
		result, err = h.service.Get(r.Context(), env, eventID)
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if err := httpresponse.WriteJSON(w, http.StatusOK, result); err != nil {
		h.boundary.logger.ErrorContext(r.Context(), "Could not send reconciliation response", "event", "reconciliation.response.failed", "error", err)
	}
}

func (h reconciliationHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, models.ErrReconciliationInvalid):
		_ = httpresponse.WriteError(w, http.StatusBadRequest, "invalid_reconciliation", "Provide a reason of 1 to 240 characters.")
	case errors.Is(err, models.ErrReconciliationNotFound):
		_ = httpresponse.WriteError(w, http.StatusNotFound, "event_not_found", "This event is unavailable in this environment.")
	case errors.Is(err, models.ErrReconciliationDenied):
		_ = httpresponse.WriteError(w, http.StatusConflict, "reconciliation_denied", "Denied usage cannot be reconciled.")
	case errors.Is(err, models.ErrReconciliationConflict):
		_ = httpresponse.WriteError(w, http.StatusConflict, "reconciliation_conflict", "This event was already reconciled with a different reason. Load its reconciliation to inspect the result.")
	case errors.Is(err, models.ErrReconciliationReview):
		_ = httpresponse.WriteError(w, http.StatusConflict, "reconciliation_review_required", "Load the reconciliation status and review the balance history before retrying.")
	default:
		h.boundary.logger.ErrorContext(r.Context(), "Could not process usage reconciliation", "event", "reconciliation.failed", "error", err)
		_ = httpresponse.WriteError(w, http.StatusInternalServerError, "reconciliation_failed", "Consumel could not process the reconciliation. Check its status before retrying.")
	}
}
