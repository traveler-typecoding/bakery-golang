package sales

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

// Permission resource, as listed in auth.Resources.
const resourceCustomers = "customers"

// Handler is the HTTP layer for /customers.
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

	customers := rg.Group("/customers")
	customers.GET("", can(resourceCustomers, auth.ActionRead), h.listCustomers)
	customers.POST("", can(resourceCustomers, auth.ActionCreate), h.createCustomer)
	customers.GET("/:id", can(resourceCustomers, auth.ActionRead), h.getCustomer)
	customers.PUT("/:id", can(resourceCustomers, auth.ActionUpdate), h.updateCustomer)
	customers.DELETE("/:id", can(resourceCustomers, auth.ActionDelete), h.deleteCustomer)
}

// customerRequest is the body of POST and PUT. PUT replaces every field, so
// a missing optional field clears it. loyalty_points isn't accepted.
type customerRequest struct {
	Name      string `json:"name" binding:"required"`
	Phone     string `json:"phone"`
	Email     string `json:"email"`
	BirthDate string `json:"birth_date"` // YYYY-MM-DD
	Notes     string `json:"notes"`
}

func (r customerRequest) input() CustomerInput {
	return CustomerInput{
		Name: r.Name, Phone: r.Phone, Email: r.Email, BirthDate: r.BirthDate, Notes: r.Notes,
	}
}

// Response bodies carry request_id next to their fields.
type (
	customersResponse struct {
		Customers []Customer `json:"customers"`
		HasMore   bool       `json:"has_more"` // more customers match than were returned
		RequestID string     `json:"request_id"`
	}
	customerResponse struct {
		Customer
		RequestID string `json:"request_id"`
	}
)

// GET /customers?q=budi&limit=50  -> up to limit customers by name
func (h *Handler) listCustomers(c *gin.Context) {
	limit := 0
	if s := c.Query("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil {
			apierror.Abort(c, http.StatusBadRequest, "limit must be a number")
			return
		}
		limit = n
	}
	list, more, err := h.svc.ListCustomers(c.Request.Context(), c.Query("q"), limit)
	if err != nil {
		fail(c, "list customers", err)
		return
	}
	c.JSON(http.StatusOK, customersResponse{Customers: list, HasMore: more, RequestID: reqID(c)})
}

// GET /customers/:id
func (h *Handler) getCustomer(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	cu, err := h.svc.GetCustomer(c.Request.Context(), id)
	if err != nil {
		fail(c, "get customer", err)
		return
	}
	c.JSON(http.StatusOK, customerResponse{Customer: cu, RequestID: reqID(c)})
}

// POST /customers  {"name": "Budi", "phone"?, "email"?, "birth_date"?, "notes"?}  -> 201 customer
func (h *Handler) createCustomer(c *gin.Context) {
	var req customerRequest
	if !bind(c, &req, "name is required") {
		return
	}
	cu, err := h.svc.CreateCustomer(c.Request.Context(), req.input())
	if err != nil {
		fail(c, "create customer", err)
		return
	}
	c.JSON(http.StatusCreated, customerResponse{Customer: cu, RequestID: reqID(c)})
}

// PUT /customers/:id  same body as POST
func (h *Handler) updateCustomer(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req customerRequest
	if !bind(c, &req, "name is required") {
		return
	}
	cu, err := h.svc.UpdateCustomer(c.Request.Context(), id, req.input())
	if err != nil {
		fail(c, "update customer", err)
		return
	}
	c.JSON(http.StatusOK, customerResponse{Customer: cu, RequestID: reqID(c)})
}

// DELETE /customers/:id  -> 204; 409 while a sale refers to it
func (h *Handler) deleteCustomer(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteCustomer(c.Request.Context(), id); err != nil {
		fail(c, "delete customer", err)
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
	slog.ErrorContext(c.Request.Context(), "sales request failed", "op", op, "err", err)
	apierror.Abort(c, http.StatusInternalServerError, "internal server error")
}
