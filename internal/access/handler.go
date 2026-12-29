package access

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"bakery-golang/internal/apierror"
	"bakery-golang/internal/auth"
	"bakery-golang/internal/requestid"
)

// maxListItems caps the codes in one request body; the catalog is far smaller.
const maxListItems = 1000

// Handler is the HTTP layer for /admin: it reads requests and writes JSON.
type Handler struct {
	svc *Service
}

func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// RegisterRoutes adds the endpoints to rg. rg must already require a
// logged-in super admin (auth.RequireAuth + auth.RequireSuperAdmin).
func (h *Handler) RegisterRoutes(rg *gin.RouterGroup) {
	rg.GET("/permissions", h.listPermissions)

	rg.GET("/roles", h.listRoles)
	rg.POST("/roles", h.createRole)
	rg.GET("/roles/:id", h.getRole)
	rg.PUT("/roles/:id", h.renameRole)
	rg.DELETE("/roles/:id", h.deleteRole)
	rg.PUT("/roles/:id/permissions", h.setRolePermissions)

	rg.GET("/users", h.listUsers)
	rg.POST("/users", h.createUser)
	rg.GET("/users/:id", h.getUser)
	rg.PUT("/users/:id", h.updateUser)
	rg.PUT("/users/:id/password", h.setPassword)
	rg.PUT("/users/:id/roles", h.setUserRoles)
	rg.PUT("/users/:id/permissions", h.setUserOverrides)
	rg.POST("/users/:id/assignments", h.addAssignment)
	rg.PUT("/users/:id/assignments/:assignmentId/end", h.endAssignment)
}

// Request bodies. Pointer fields tell a missing field apart from an empty
// list, so a forgotten field can't silently remove everything.
type (
	createRoleRequest struct {
		Code string `json:"code" binding:"required"`
		Name string `json:"name" binding:"required"`
	}
	renameRoleRequest struct {
		Name string `json:"name" binding:"required"`
	}
	permissionsRequest struct {
		Permissions *[]string `json:"permissions" binding:"required"`
	}
	rolesRequest struct {
		Roles *[]string `json:"roles" binding:"required"`
	}
	overridesRequest struct {
		Overrides *[]Override `json:"overrides" binding:"required"`
	}
	createUserRequest struct {
		Username   string   `json:"username" binding:"required"`
		Password   string   `json:"password" binding:"required"`
		FullName   string   `json:"full_name" binding:"required"`
		EmployeeNo string   `json:"employee_no" binding:"required"`
		HireDate   string   `json:"hire_date"` // YYYY-MM-DD, default today
		Roles      []string `json:"roles"`     // optional, default none
		// Optional first job: both, or neither (missing, null or 0).
		OutletID   int64 `json:"outlet_id"`
		PositionID int64 `json:"position_id"`
	}
	updateUserRequest struct {
		Username    string `json:"username" binding:"required"`
		FullName    string `json:"full_name" binding:"required"`
		LoginActive *bool  `json:"login_active" binding:"required"`
	}
	passwordRequest struct {
		Password string `json:"password" binding:"required"`
	}
	addAssignmentRequest struct {
		OutletID     int64  `json:"outlet_id" binding:"required"`
		PositionID   int64  `json:"position_id" binding:"required"`
		ValidFrom    string `json:"valid_from"` // YYYY-MM-DD, default today
		IsPrimary    *bool  `json:"is_primary" binding:"required"`
		ChangeReason string `json:"change_reason" binding:"required"`
		Note         string `json:"note"`
	}
	endAssignmentRequest struct {
		ValidTo string `json:"valid_to" binding:"required"` // YYYY-MM-DD, first day without the job
	}
)

// Response bodies carry request_id next to their fields, like /auth.
type (
	permissionsResponse struct {
		Permissions []Permission `json:"permissions"`
		RequestID   string       `json:"request_id"`
	}
	rolesResponse struct {
		Roles     []Role `json:"roles"`
		RequestID string `json:"request_id"`
	}
	roleResponse struct {
		Role
		RequestID string `json:"request_id"`
	}
	usersResponse struct {
		Users     []UserSummary `json:"users"`
		RequestID string        `json:"request_id"`
	}
	userAccessResponse struct {
		UserAccess
		RequestID string `json:"request_id"`
	}
)

// GET /admin/permissions
func (h *Handler) listPermissions(c *gin.Context) {
	list, err := h.svc.ListPermissions(c.Request.Context())
	if err != nil {
		fail(c, "list permissions", err)
		return
	}
	c.JSON(http.StatusOK, permissionsResponse{Permissions: list, RequestID: reqID(c)})
}

// GET /admin/roles
func (h *Handler) listRoles(c *gin.Context) {
	list, err := h.svc.ListRoles(c.Request.Context())
	if err != nil {
		fail(c, "list roles", err)
		return
	}
	c.JSON(http.StatusOK, rolesResponse{Roles: list, RequestID: reqID(c)})
}

// POST /admin/roles  {"code": "staff", "name": "Staff"}  -> 201 role
func (h *Handler) createRole(c *gin.Context) {
	var req createRoleRequest
	if !bind(c, &req, "code and name are required") {
		return
	}
	role, err := h.svc.CreateRole(c.Request.Context(), req.Code, req.Name)
	if err != nil {
		fail(c, "create role", err)
		return
	}
	c.JSON(http.StatusCreated, roleResponse{Role: role, RequestID: reqID(c)})
}

// GET /admin/roles/:id
func (h *Handler) getRole(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	role, err := h.svc.GetRole(c.Request.Context(), id)
	if err != nil {
		fail(c, "get role", err)
		return
	}
	c.JSON(http.StatusOK, roleResponse{Role: role, RequestID: reqID(c)})
}

// PUT /admin/roles/:id  {"name": "Store Staff"}
func (h *Handler) renameRole(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req renameRoleRequest
	if !bind(c, &req, "name is required") {
		return
	}
	role, err := h.svc.RenameRole(c.Request.Context(), id, req.Name)
	if err != nil {
		fail(c, "rename role", err)
		return
	}
	c.JSON(http.StatusOK, roleResponse{Role: role, RequestID: reqID(c)})
}

// DELETE /admin/roles/:id  -> 204
func (h *Handler) deleteRole(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	if err := h.svc.DeleteRole(c.Request.Context(), id); err != nil {
		fail(c, "delete role", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// PUT /admin/roles/:id/permissions  {"permissions": ["outlets.read", ...]}
func (h *Handler) setRolePermissions(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req permissionsRequest
	if !bind(c, &req, "permissions is required (use [] for none)") || !withinLimit(c, len(*req.Permissions)) {
		return
	}
	role, err := h.svc.SetRolePermissions(c.Request.Context(), actorID(c), id, *req.Permissions)
	if err != nil {
		fail(c, "set role permissions", err)
		return
	}
	c.JSON(http.StatusOK, roleResponse{Role: role, RequestID: reqID(c)})
}

// GET /admin/users
func (h *Handler) listUsers(c *gin.Context) {
	list, err := h.svc.ListUsers(c.Request.Context())
	if err != nil {
		fail(c, "list users", err)
		return
	}
	c.JSON(http.StatusOK, usersResponse{Users: list, RequestID: reqID(c)})
}

// GET /admin/users/:id  -> roles, overrides and effective permissions
func (h *Handler) getUser(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	ua, err := h.svc.UserAccess(c.Request.Context(), id)
	if err != nil {
		fail(c, "get user access", err)
		return
	}
	c.JSON(http.StatusOK, userAccessResponse{UserAccess: ua, RequestID: reqID(c)})
}

// POST /admin/users
//
//	{"username": "lucky", "password": "...", "full_name": "Lucky",
//	 "employee_no": "EMP-0002", "hire_date": "2026-01-05", "roles": ["staff"],
//	 "outlet_id": 1, "position_id": 2}
//
// -> 201 user access
func (h *Handler) createUser(c *gin.Context) {
	var req createUserRequest
	if !bind(c, &req, "username, password, full_name and employee_no are required") ||
		!withinLimit(c, len(req.Roles)) {
		return
	}
	ua, err := h.svc.CreateUser(c.Request.Context(), actorID(c), CreateUserInput{
		Username: req.Username, Password: req.Password, FullName: req.FullName,
		EmployeeNo: req.EmployeeNo, HireDate: req.HireDate, Roles: req.Roles,
		OutletID: req.OutletID, PositionID: req.PositionID,
	})
	if err != nil {
		fail(c, "create user", err)
		return
	}
	c.JSON(http.StatusCreated, userAccessResponse{UserAccess: ua, RequestID: reqID(c)})
}

// PUT /admin/users/:id  {"username": "lucky", "full_name": "Lucky", "login_active": true}
func (h *Handler) updateUser(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req updateUserRequest
	if !bind(c, &req, "username, full_name and login_active are required") {
		return
	}
	ua, err := h.svc.UpdateUser(c.Request.Context(), actorID(c), id, UserUpdate{
		Username: req.Username, FullName: req.FullName, LoginActive: *req.LoginActive,
	})
	if err != nil {
		fail(c, "update user", err)
		return
	}
	c.JSON(http.StatusOK, userAccessResponse{UserAccess: ua, RequestID: reqID(c)})
}

// PUT /admin/users/:id/password  {"password": "..."}  -> 204
// The user is logged out on every device.
func (h *Handler) setPassword(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req passwordRequest
	if !bind(c, &req, "password is required") {
		return
	}
	if err := h.svc.SetPassword(c.Request.Context(), id, req.Password); err != nil {
		fail(c, "set password", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// PUT /admin/users/:id/roles  {"roles": ["staff"]}
func (h *Handler) setUserRoles(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req rolesRequest
	if !bind(c, &req, "roles is required (use [] for none)") || !withinLimit(c, len(*req.Roles)) {
		return
	}
	ua, err := h.svc.SetUserRoles(c.Request.Context(), actorID(c), id, *req.Roles)
	if err != nil {
		fail(c, "set user roles", err)
		return
	}
	c.JSON(http.StatusOK, userAccessResponse{UserAccess: ua, RequestID: reqID(c)})
}

// PUT /admin/users/:id/permissions
//
//	{"overrides": [{"permission": "outlets.create", "effect": "allow"}]}
func (h *Handler) setUserOverrides(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req overridesRequest
	if !bind(c, &req, "overrides is required (use [] for none)") || !withinLimit(c, len(*req.Overrides)) {
		return
	}
	ua, err := h.svc.SetUserOverrides(c.Request.Context(), actorID(c), id, *req.Overrides)
	if err != nil {
		fail(c, "set user overrides", err)
		return
	}
	c.JSON(http.StatusOK, userAccessResponse{UserAccess: ua, RequestID: reqID(c)})
}

// POST /admin/users/:id/assignments  -> 201 user access
//
//	{"outlet_id": 1, "position_id": 2, "valid_from": "2026-07-01",
//	 "is_primary": true, "change_reason": "promotion", "note": "..."}
//
// A main job (is_primary) replaces the current main job from valid_from.
func (h *Handler) addAssignment(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	var req addAssignmentRequest
	if !bind(c, &req, "outlet_id, position_id, is_primary and change_reason are required") {
		return
	}
	ua, err := h.svc.AddAssignment(c.Request.Context(), actorID(c), id, AddAssignmentInput{
		OutletID: req.OutletID, PositionID: req.PositionID, ValidFrom: req.ValidFrom,
		IsPrimary: *req.IsPrimary, ChangeReason: req.ChangeReason, Note: req.Note,
	})
	if err != nil {
		fail(c, "add assignment", err)
		return
	}
	c.JSON(http.StatusCreated, userAccessResponse{UserAccess: ua, RequestID: reqID(c)})
}

// PUT /admin/users/:id/assignments/:assignmentId/end  {"valid_to": "2026-07-01"}
// Ending a job on its start date removes it.
func (h *Handler) endAssignment(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	assignmentID, err := strconv.ParseInt(c.Param("assignmentId"), 10, 64)
	if err != nil || assignmentID <= 0 {
		apierror.Abort(c, http.StatusBadRequest, "assignment id must be a positive number")
		return
	}
	var req endAssignmentRequest
	if !bind(c, &req, "valid_to is required") {
		return
	}
	ua, err := h.svc.EndAssignment(c.Request.Context(), id, assignmentID, req.ValidTo)
	if err != nil {
		fail(c, "end assignment", err)
		return
	}
	c.JSON(http.StatusOK, userAccessResponse{UserAccess: ua, RequestID: reqID(c)})
}

func bind(c *gin.Context, req any, message string) bool {
	if err := c.ShouldBindJSON(req); err != nil {
		apierror.Abort(c, http.StatusBadRequest, message)
		return false
	}
	return true
}

func withinLimit(c *gin.Context, n int) bool {
	if n > maxListItems {
		apierror.Abort(c, http.StatusBadRequest, fmt.Sprintf("at most %d items per request", maxListItems))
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

// actorID is the super admin making the change, stored as granted_by.
func actorID(c *gin.Context) int64 {
	id, _ := auth.CurrentIdentity(c)
	return id.UserID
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
	slog.ErrorContext(c.Request.Context(), "access request failed", "op", op, "err", err)
	apierror.Abort(c, http.StatusInternalServerError, "internal server error")
}
