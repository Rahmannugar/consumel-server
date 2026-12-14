package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	auth "github.com/Rahmannugar/consumel-server/internal/authentication/handlers"
	"github.com/Rahmannugar/consumel-server/internal/common/httpresponse"
	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type AllowancePlanService interface {
	Create(context.Context, uuid.UUID, models.BalanceMutationSource, models.AllowancePlanCreateRequest) (models.AllowancePlan, error)
	Update(context.Context, uuid.UUID, string, models.BalanceMutationSource, models.AllowancePlanUpdateRequest) (models.AllowancePlan, error)
	Get(context.Context, uuid.UUID, string) (models.AllowancePlan, error)
	List(context.Context, uuid.UUID, string, *models.OperationListCursor, int) (models.AllowancePlans, error)
	ListAssignments(context.Context, uuid.UUID, string, uuid.UUID, int) (models.AllowancePlanAssignments, error)
	ListRevisions(context.Context, uuid.UUID, string, int64, int) (models.AllowancePlanRevisionPage, error)
	Archive(context.Context, uuid.UUID, string, int64) error
}
type AllowancePlanHandler struct {
	boundary *Handler
	service  AllowancePlanService
}

func RegisterAllowancePlanRoutes(router gin.IRouter, keys auth.APIKeyAuthenticator, resolver auth.TenantResolver, authorizer ProjectEnvironmentAuthorizer, service AllowancePlanService, logger *slog.Logger) {
	h := &AllowancePlanHandler{boundary: &Handler{resolver: resolver, authorizer: authorizer, logger: logger}, service: service}
	public := router.Group("/v1/allowance-plans", auth.RequireProjectAPIKey(keys, logger))
	dashboard := router.Group("/v1/projects/:projectID/environments/:environment/allowance-plans", balanceDashboardPathParameters())
	for _, g := range []*gin.RouterGroup{public, dashboard} {
		g.GET("", allowancePlanPathParameters(), balanceTelemetry("allowance_plans.list", "allowance_plans.listed", "Allowance plans loaded"), gin.WrapF(h.List))
		g.POST("", allowancePlanPathParameters(), balanceTelemetry("allowance_plans.create", "allowance_plans.created", "Allowance plan created"), gin.WrapF(h.Create))
		g.GET("/:planKey/assignments", allowancePlanPathParameters(), balanceTelemetry("allowance_plans.assignments.list", "allowance_plans.assignments.listed", "Allowance plan assignments loaded"), gin.WrapF(h.ListAssignments))
		g.GET("/:planKey/revisions", allowancePlanPathParameters(), balanceTelemetry("allowance_plans.revisions.list", "allowance_plans.revisions.listed", "Allowance plan revisions loaded"), gin.WrapF(h.ListRevisions))
		g.GET("/:planKey", allowancePlanPathParameters(), balanceTelemetry("allowance_plans.get", "allowance_plans.loaded", "Allowance plan loaded"), gin.WrapF(h.Get))
		g.PUT("/:planKey", allowancePlanPathParameters(), balanceTelemetry("allowance_plans.update", "allowance_plans.updated", "Allowance plan updated"), gin.WrapF(h.Update))
		g.DELETE("/:planKey", allowancePlanPathParameters(), balanceTelemetry("allowance_plans.archive", "allowance_plans.archived", "Allowance plan archived"), gin.WrapF(h.Archive))
	}
}
func allowancePlanPathParameters() gin.HandlerFunc {
	return func(c *gin.Context) { c.Request.SetPathValue("planKey", c.Param("planKey")); c.Next() }
}
func (h *AllowancePlanHandler) Create(w http.ResponseWriter, r *http.Request) {
	env, source, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	var in models.AllowancePlanCreateRequest
	if !decodeBalanceRequest(w, r, &in) {
		return
	}
	out, err := h.service.Create(r.Context(), env, source, in)
	h.respond(w, r, out, err)
}
func (h *AllowancePlanHandler) Update(w http.ResponseWriter, r *http.Request) {
	env, source, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	var in models.AllowancePlanUpdateRequest
	if !decodeBalanceRequest(w, r, &in) {
		return
	}
	out, err := h.service.Update(r.Context(), env, r.PathValue("planKey"), source, in)
	h.respond(w, r, out, err)
}
func (h *AllowancePlanHandler) Get(w http.ResponseWriter, r *http.Request) {
	env, _, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	out, err := h.service.Get(r.Context(), env, r.PathValue("planKey"))
	h.respond(w, r, out, err)
}
func (h *AllowancePlanHandler) List(w http.ResponseWriter, r *http.Request) {
	env, _, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	cursor, err := models.DecodeOperationCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		_ = httpresponse.WriteError(w, 400, "invalid_cursor", "Use the next cursor returned for this environment.")
		return
	}
	limit, err := balanceDetailListLimit(r.URL.Query().Get("limit"))
	if err != nil {
		h.respond(w, r, models.AllowancePlan{}, models.ErrAllowancePlanInvalid)
		return
	}
	out, err := h.service.List(r.Context(), env, r.URL.Query().Get("meterKey"), cursor, limit)
	if err != nil {
		h.respond(w, r, models.AllowancePlan{}, err)
		return
	}
	if err = httpresponse.WriteJSON(w, 200, out); err != nil {
		h.boundary.logResponseFailure(r, err)
	}
}
func (h *AllowancePlanHandler) Archive(w http.ResponseWriter, r *http.Request) {
	env, _, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	version, err := strconv.ParseInt(r.URL.Query().Get("version"), 10, 64)
	if err != nil || version < 1 {
		h.respond(w, r, models.AllowancePlan{}, models.ErrAllowancePlanInvalid)
		return
	}
	if err = h.service.Archive(r.Context(), env, r.PathValue("planKey"), version); err != nil {
		h.respond(w, r, models.AllowancePlan{}, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func (h *AllowancePlanHandler) respond(w http.ResponseWriter, r *http.Request, out any, err error) {
	switch {
	case errors.Is(err, models.ErrAllowancePlanNotFound):
		_ = httpresponse.WriteError(w, 404, "allowance_plan_not_found", "Choose an active allowance plan in this environment.")
	case errors.Is(err, models.ErrAllowancePlanInvalid):
		_ = httpresponse.WriteError(w, 400, "invalid_allowance_plan", "Use a unique lowercase key, a name, a supported interval, positive quantity, and nonnegative rollover cap.")
	case errors.Is(err, models.ErrAllowancePlanConflict):
		_ = httpresponse.WriteError(w, 409, "allowance_plan_version_conflict", "Reload the allowance plan before editing, or choose a different key when creating.")
	case errors.Is(err, models.ErrAllowancePlanInUse):
		_ = httpresponse.WriteError(w, 409, "allowance_plan_in_use", "Detach or switch customers and wait for pending changes before archiving this plan.")
	case err != nil:
		h.boundary.writeBalanceError(w, r, err)
	default:
		if err = httpresponse.WriteJSON(w, 200, out); err != nil {
			h.boundary.logResponseFailure(r, err)
		}
	}
}

func (h *AllowancePlanHandler) ListAssignments(w http.ResponseWriter, r *http.Request) {
	env, _, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	limit, ok := planAuditPageSize(w, r)
	if !ok {
		return
	}
	var after uuid.UUID
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		var err error
		after, err = uuid.Parse(raw)
		if err != nil || after == uuid.Nil {
			writeInvalidPlanAuditCursor(w)
			return
		}
	}
	out, err := h.service.ListAssignments(r.Context(), env, r.PathValue("planKey"), after, limit)
	h.respond(w, r, out, err)
}

func (h *AllowancePlanHandler) ListRevisions(w http.ResponseWriter, r *http.Request) {
	env, _, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	limit, ok := planAuditPageSize(w, r)
	if !ok {
		return
	}
	var before int64
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		var err error
		before, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || before < 1 {
			writeInvalidPlanAuditCursor(w)
			return
		}
	}
	out, err := h.service.ListRevisions(r.Context(), env, r.PathValue("planKey"), before, limit)
	h.respond(w, r, out, err)
}

func planAuditPageSize(w http.ResponseWriter, r *http.Request) (int, bool) {
	limit, err := balanceDetailListLimit(r.URL.Query().Get("limit"))
	if err != nil {
		_ = httpresponse.WriteError(w, http.StatusBadRequest, "invalid_limit", "Choose an allowance plan page size between 1 and 100.")
	}
	return limit, err == nil
}

func writeInvalidPlanAuditCursor(w http.ResponseWriter) {
	_ = httpresponse.WriteError(w, http.StatusBadRequest, "invalid_cursor", "Use the next cursor returned for this allowance plan view.")
}
