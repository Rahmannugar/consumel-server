package handlers

import (
	"context"
	"net/http"
	"strconv"

	models "github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type SegmentService interface {
	Segments(context.Context, uuid.UUID, string, uuid.UUID, int) (models.SegmentPage, error)
	Members(context.Context, uuid.UUID, string, uuid.UUID, uuid.UUID, int) (models.MemberPage, error)
	CreateSegment(context.Context, uuid.UUID, string, models.SegmentCreate) (models.Segment, error)
	ArchiveSegment(context.Context, uuid.UUID, string, uuid.UUID, int64) error
	ChangeMembership(context.Context, uuid.UUID, string, uuid.UUID, models.BalanceMutationSource, models.MembershipChange) (models.Segment, error)
}

func (h *AllowancePlanHandler) segmentRoutes(g *gin.RouterGroup) {
	segments := g.Group("/:planKey/segments", allowancePlanPathParameters())
	segments.GET("", balanceTelemetry("allowance_segments.list", "allowance_segments.listed", "Allowance segments loaded"), h.segmentPage)
	segments.POST("", balanceTelemetry("allowance_segments.create", "allowance_segments.created", "Allowance segment created"), h.writeSegment)
	segments.DELETE("/:segmentID", balanceTelemetry("allowance_segments.archive", "allowance_segments.archived", "Allowance segment archived"), h.writeSegment)
	segments.GET("/:segmentID/members", balanceTelemetry("allowance_segments.members", "allowance_segments.members.loaded", "Segment members loaded"), h.segmentPage)
	segments.PUT("/:segmentID/members", balanceTelemetry("allowance_segments.members.change", "allowance_segments.members.changed", "Segment membership changed"), h.writeSegment)
}

func (h *AllowancePlanHandler) segmentPage(c *gin.Context) {
	r, w := c.Request, c.Writer
	env, _, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	limit, ok := planAuditPageSize(w, r)
	if !ok {
		return
	}
	var after uuid.UUID
	if raw := c.Query("cursor"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			writeInvalidPlanAuditCursor(w)
			return
		}
		after = id
	}
	if c.Param("segmentID") == "" {
		out, err := h.service.Segments(r.Context(), env, c.Param("planKey"), after, limit)
		h.respond(w, r, out, err)
		return
	}
	id, err := uuid.Parse(c.Param("segmentID"))
	if err != nil {
		h.respond(w, r, nil, models.ErrSegmentInvalid)
		return
	}
	out, err := h.service.Members(r.Context(), env, c.Param("planKey"), id, after, limit)
	h.respond(w, r, out, err)
}

func (h *AllowancePlanHandler) writeSegment(c *gin.Context) {
	r, w := c.Request, c.Writer
	env, source, ok := h.boundary.mutationContext(w, r)
	if !ok {
		return
	}
	key := c.Param("planKey")
	if r.Method == http.MethodPost {
		var input models.SegmentCreate
		if !decodeBalanceRequest(w, r, &input) {
			return
		}
		out, err := h.service.CreateSegment(r.Context(), env, key, input)
		h.respond(w, r, out, err)
		return
	}
	id, err := uuid.Parse(c.Param("segmentID"))
	if err != nil {
		h.respond(w, r, nil, models.ErrSegmentInvalid)
		return
	}
	if r.Method == http.MethodDelete {
		version, err := strconv.ParseInt(c.Query("version"), 10, 64)
		if err != nil {
			h.respond(w, r, nil, models.ErrSegmentInvalid)
			return
		}
		if err = h.service.ArchiveSegment(r.Context(), env, key, id, version); err != nil {
			h.respond(w, r, nil, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var input models.MembershipChange
	if !decodeBalanceRequest(w, r, &input) {
		return
	}
	out, err := h.service.ChangeMembership(r.Context(), env, key, id, source, input)
	h.respond(w, r, out, err)
}
