package org

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/apierror"
	"bakery-golang/internal/auth"
	"bakery-golang/internal/requestid"
)

// Permission resources, as listed in auth.Resources.
const (
	resourceOutlets   = "outlets"
	resourcePositions = "positions"
)

// Handler is the HTTP layer for /outlets and /positions.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes adds the endpoints to rg, each behind its own permission.
// rg must already require a logged-in user (auth.RequireAuth).
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	can := auth.RequirePermission

	outlets := rg.Group("/outlets")
	outlets.GET("", can(resourceOutlets, auth.ActionRead), h.listOutlets)
	outlets.POST("", can(resourceOutlets, auth.ActionCreate), h.createOutlet)
	outlets.GET("/:id", can(resourceOutlets, auth.ActionRead), h.getOutlet)
	outlets.PUT("/:id", can(resourceOutlets, auth.ActionUpdate), h.updateOutlet)
	outlets.DELETE("/:id", can(resourceOutlets, auth.ActionDelete), h.deleteOutlet)

	positions := rg.Group("/positions")
	positions.GET("", can(resourcePositions, auth.ActionRead), h.listPositions)
	positions.POST("", can(resourcePositions, auth.ActionCreate), h.createPosition)
	positions.GET("/:id", can(resourcePositions, auth.ActionRead), h.getPosition)
	positions.PUT("/:id", can(resourcePositions, auth.ActionUpdate), h.updatePosition)
	positions.DELETE("/:id", can(resourcePositions, auth.ActionDelete), h.deletePosition)
}

// Request bodies. PUT replaces every editable field; is_active is a pointer
// so a forgotten field is a 400 instead of silently deactivating.
type (
	createOutletRequest struct {
		Code    string `json:"code" binding:"required"`
		Name    string `json:"name" binding:"required"`
		Address string `json:"address"`
	}
	updateOutletRequest struct {
		Code     string `json:"code" binding:"required"`
		Name     string `json:"name" binding:"required"`
		Address  string `json:"address"` // missing or "" clears it
		IsActive *bool  `json:"is_active" binding:"required"`
	}
	createPositionRequest struct {
		Code string `json:"code" binding:"required"`
		Name string `json:"name" binding:"required"`
	}
	updatePositionRequest struct {
		Code     string `json:"code" binding:"required"`
		Name     string `json:"name" binding:"required"`
		IsActive *bool  `json:"is_active" binding:"required"`
	}
)

// Response bodies carry request_id next to their fields.
type (
	outletsResponse struct {
		Outlets   []Outlet `json:"outlets"`
		RequestID string   `json:"request_id"`
	}
	outletResponse struct {
		Outlet
		RequestID string `json:"request_id"`
	}
	positionsResponse struct {
		Positions []Position `json:"positions"`
		RequestID string     `json:"request_id"`
	}
	positionResponse struct {
		Position
		RequestID string `json:"request_id"`
	}
)

// GET /outlets
func (h *Handler) listOutlets(c *gin.Context) {
	list, err := h.svc.ListOutlets(c.Request.Context())
	if err != nil {
		fail(c, "list outlets", err)
		return
	}
	c.JSON(http.StatusOK, outletsResponse{Outlets: list, RequestID: reqID(c)})
}

// GET /outlets/:id
func (h *Handler) getOutlet(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	o, err := h.svc.GetOutlet(c.Request.Context(), id)
	if err != nil {
		fail(c, "get outlet", err)
		return
	}
	c.JSON(http.StatusOK, outletResponse{Outlet: o, RequestID: reqID(c)})
}

// POST /outlets  {"code": "JKT-01", "name": "Jakarta Central", "address": "..."}  -> 201 outlet
func (h *Handler) createOutlet(c *gin.Context) {
	var req createOutletRequest
	if !bind(c, &req, "code and name are required") {
		return
	}
	o, err := h.svc.CreateOutlet(c.Request.Context(), OutletInput{
		Code: req.Code, Name: req.Name, Address: req.Address,
	})
	if err != nil {
		fail(c, "create outlet", err)
		return
	}
	c.JSON(http.StatusCreated, outletResponse{Outlet: o, RequestID: reqID(c)})
}

// PUT /outlets/:id  {"code", "name", "address", "is_active"}
func (h *Handler) updateOutlet(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req updateOutletRequest
	if !bind(c, &req, "code, name and is_active are required") {
		return
	}
	o, err := h.svc.UpdateOutlet(c.Request.Context(), id, OutletInput{
		Code: req.Code, Name: req.Name, Address: req.Address, IsActive: *req.IsActive,
	})
	if err != nil {
		fail(c, "update outlet", err)
		return
	}
	c.JSON(http.StatusOK, outletResponse{Outlet: o, RequestID: reqID(c)})
}

// DELETE /outlets/:id  -> 204; 409 while anything refers to it
func (h *Handler) deleteOutlet(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteOutlet(c.Request.Context(), id); err != nil {
		fail(c, "delete outlet", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// GET /positions
func (h *Handler) listPositions(c *gin.Context) {
	list, err := h.svc.ListPositions(c.Request.Context())
	if err != nil {
		fail(c, "list positions", err)
		return
	}
	c.JSON(http.StatusOK, positionsResponse{Positions: list, RequestID: reqID(c)})
}

// GET /positions/:id
func (h *Handler) getPosition(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	p, err := h.svc.GetPosition(c.Request.Context(), id)
	if err != nil {
		fail(c, "get position", err)
		return
	}
	c.JSON(http.StatusOK, positionResponse{Position: p, RequestID: reqID(c)})
}

// POST /positions  {"code": "baker", "name": "Baker"}  -> 201 position
func (h *Handler) createPosition(c *gin.Context) {
	var req createPositionRequest
	if !bind(c, &req, "code and name are required") {
		return
	}
	p, err := h.svc.CreatePosition(c.Request.Context(), PositionInput{Code: req.Code, Name: req.Name})
	if err != nil {
		fail(c, "create position", err)
		return
	}
	c.JSON(http.StatusCreated, positionResponse{Position: p, RequestID: reqID(c)})
}

// PUT /positions/:id  {"code", "name", "is_active"}
func (h *Handler) updatePosition(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req updatePositionRequest
	if !bind(c, &req, "code, name and is_active are required") {
		return
	}
	p, err := h.svc.UpdatePosition(c.Request.Context(), id, PositionInput{
		Code: req.Code, Name: req.Name, IsActive: *req.IsActive,
	})
	if err != nil {
		fail(c, "update position", err)
		return
	}
	c.JSON(http.StatusOK, positionResponse{Position: p, RequestID: reqID(c)})
}

// DELETE /positions/:id  -> 204; 409 while an employee assignment refers to it
func (h *Handler) deletePosition(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.svc.DeletePosition(c.Request.Context(), id); err != nil {
		fail(c, "delete position", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func bind(c *gin.Context, req any, message string) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		apierror.Abort(c, http.StatusBadRequest, message)
		return false
	}
	return true
}

func pathID(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		apierror.Abort(c, http.StatusBadRequest, "id must be a positive number")
		return 0, false
	}
	return id, true
}

func reqID(c *gin.Context) string {
	return requestid.FromContext(c.Request.Context())
}

// fail maps an *Error to 400/404/409 with its message. Anything else is
// logged (with request_id) and hidden behind a generic 500.
func fail(c *gin.Context, op string, err error) {
	var e *Error
	if errors.As(err, &e) {
		status := map[Kind]int{
			KindInvalid:  http.StatusBadRequest,
			KindNotFound: http.StatusNotFound,
			KindConflict: http.StatusConflict,
		}[e.Kind]
		if status == 0 {
			status = http.StatusBadRequest
		}
		apierror.Abort(c, status, e.Message)
		return
	}
	slog.ErrorContext(c.Request.Context(), "org request failed", "op", op, "err", err)
	apierror.Abort(c, http.StatusInternalServerError, "internal server error")
}
